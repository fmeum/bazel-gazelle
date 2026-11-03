/* Copyright 2017 The Bazel Authors. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

   http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// gen_std_package_list generates a .go file containing the set of standard
// library packages that code outside the standard library can import. Gazelle
// uses this set to determine whether an import path is in the standard library.
//
// Paths under cmd and vendor and paths with an internal, testdata or
// _-prefixed element are omitted, since they can't be imported.
//
// The set is the union of the packages in all inputs. Pass the existing list
// with -base to keep its entries: public packages aren't removed from the
// standard library, so entries only need to be added, and keeping them makes
// the list work with older Go SDKs too.
//
// Usage:
//
//	gen_std_package_list -out=out.go [-base=std_package_list.go] [-packages_txt=packages.txt] [-goroot=GOROOT] [-missing_only]
//
// With -missing_only, the output is a file whose init function adds the packages
// that are missing from -base, for Bazel builds with a newer Go SDK.
//
// -packages_txt reads a text file with one standard library directory per line,
// as produced by rules_go's Go SDK. -goroot lists the directories of
// GOROOT/src instead. To add the packages of a new Go release, run from the
// repository root:
//
//	go run ./language/go/gen_std_package_list \
//	    -base=language/go/std_package_list.go \
//	    -goroot="$(GOTOOLCHAIN=go1.N.0 go env GOROOT)" \
//	    -out=language/go/std_package_list.go
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/template"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("gen_std_package_list: ")

	var basePath, packagesTxtPath, goroot, outPath string
	var missingOnly bool
	flag.StringVar(&basePath, "base", "", "existing std_package_list.go whose entries are kept")
	flag.StringVar(&packagesTxtPath, "packages_txt", "", "text file listing standard library directories, one per line")
	flag.StringVar(&goroot, "goroot", "", "GOROOT whose src directory is searched for packages")
	flag.StringVar(&outPath, "out", "", "path of the .go file to write")
	flag.BoolVar(&missingOnly, "missing_only", false, "write an init function that adds the packages missing from -base instead of a complete list")
	flag.Parse()
	if outPath == "" || flag.NArg() > 0 || (basePath == "" && packagesTxtPath == "" && goroot == "") || (missingOnly && basePath == "") {
		log.Fatal("usage: gen_std_package_list -out=out.go [-base=std_package_list.go] [-packages_txt=packages.txt] [-goroot=GOROOT] [-missing_only]")
	}

	var basePkgs, pkgs []string
	if basePath != "" {
		var err error
		basePkgs, err = readStdPackageList(basePath)
		if err != nil {
			log.Fatal(err)
		}
	}
	if packagesTxtPath != "" {
		txtPkgs, err := readPackagesTxt(packagesTxtPath)
		if err != nil {
			log.Fatal(err)
		}
		pkgs = append(pkgs, txtPkgs...)
	}
	if goroot != "" {
		gorootPkgs, err := listGorootPackages(goroot)
		if err != nil {
			log.Fatal(err)
		}
		pkgs = append(pkgs, gorootPkgs...)
	}

	// Read all inputs before writing, since -base and -out may be the same file.
	var out []byte
	if missingOnly {
		out = generateMissing(basePkgs, pkgs)
	} else {
		out = generate(append(basePkgs, pkgs...))
	}
	if err := os.WriteFile(outPath, out, 0o666); err != nil {
		log.Fatal(err)
	}
}

// isPublic reports whether pkg is a standard library package that can be
// imported from outside the standard library.
func isPublic(pkg string) bool {
	if pkg == "" || pkg == "." {
		return false
	}
	elems := strings.Split(pkg, "/")
	switch elems[0] {
	case "cmd", "vendor":
		// Commands, their libraries and the standard library's copies of
		// golang.org/x packages.
		return false
	}
	for _, elem := range elems {
		if elem == "internal" || elem == "testdata" || strings.HasPrefix(elem, "_") || strings.HasPrefix(elem, ".") {
			return false
		}
	}
	return true
}

// readPackagesTxt reads a list of standard library directories, one per line.
func readPackagesTxt(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	var pkgs []string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			pkgs = append(pkgs, line)
		}
	}
	return pkgs, nil
}

// listGorootPackages returns the directories in goroot/src that contain .go
// files other than tests. Build constraints are ignored, so packages behind a
// GOEXPERIMENT are included.
func listGorootPackages(goroot string) ([]string, error) {
	srcDir := filepath.Join(goroot, "src")
	var pkgs []string
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(srcDir, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkgs = append(pkgs, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("no packages found in %s", srcDir)
	}
	return pkgs, nil
}

// readStdPackageList returns the keys of the stdPackages map in a file
// previously written by this program.
func readStdPackageList(path string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			if len(vs.Names) != 1 || vs.Names[0].Name != "stdPackages" || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				return nil, fmt.Errorf("%s: stdPackages is not a composite literal", path)
			}
			var pkgs []string
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					return nil, fmt.Errorf("%s: unexpected element in stdPackages", path)
				}
				key, ok := kv.Key.(*ast.BasicLit)
				if !ok || key.Kind != token.STRING {
					return nil, fmt.Errorf("%s: unexpected key in stdPackages", path)
				}
				pkg, err := strconv.Unquote(key.Value)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", path, err)
				}
				pkgs = append(pkgs, pkg)
			}
			return pkgs, nil
		}
	}
	return nil, errors.New(path + ": stdPackages not found")
}

// publicPackages returns the sorted, unique public packages in pkgs that
// aren't in exclude.
func publicPackages(pkgs []string, exclude []string) []string {
	seen := make(map[string]bool)
	for _, pkg := range exclude {
		seen[pkg] = true
	}
	var public []string
	for _, pkg := range pkgs {
		if isPublic(pkg) && !seen[pkg] {
			seen[pkg] = true
			public = append(public, pkg)
		}
	}
	sort.Strings(public)
	return public
}

// generate returns the contents of std_package_list.go for the public
// packages in pkgs.
func generate(pkgs []string) []byte {
	return execute(listTmpl, publicPackages(pkgs, nil))
}

// generateMissing returns the contents of a file whose init function adds the
// public packages in pkgs that aren't in basePkgs.
func generateMissing(basePkgs, pkgs []string) []byte {
	return execute(missingTmpl, publicPackages(pkgs, basePkgs))
}

func execute(tmpl *template.Template, pkgs []string) []byte {
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, pkgs); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

const header = `
/* Copyright 2017 The Bazel Authors. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

   http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Generated by gen_std_package_list.go
// DO NOT EDIT

package golang
`

var listTmpl = template.Must(template.New("std_package_list").Parse(header + `
// stdPackages contains the standard library packages that can be imported
// from outside the standard library, across all Go releases. See
// gen_std_package_list.go for how to add the packages of a new Go release.
var stdPackages = map[string]bool{
{{range . -}}
{{printf "\t%q" .}}: true,
{{end -}}
}
`))

var missingTmpl = template.Must(template.New("missing").Parse(header + `
// Adds the packages of the Go SDK that Gazelle is built with that are missing
// from std_package_list.go.
func init() {
	for _, pkg := range []string{
{{- range .}}
		{{printf "%q" .}},
{{- end}}
	} {
		stdPackages[pkg] = true
	}
}
`))
