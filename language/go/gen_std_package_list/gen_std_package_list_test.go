/* Copyright 2026 The Bazel Authors. All rights reserved.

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

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIsPublic(t *testing.T) {
	for pkg, want := range map[string]bool{
		"fmt":                                    true,
		"encoding/json/v2":                       true,
		"testing/synctest":                       true,
		"arena":                                  true,
		"":                                       false,
		"cmd":                                    false,
		"cmd/go":                                 false,
		"cmd/vendor/golang.org/x/mod/module":     false,
		"vendor":                                 false,
		"vendor/golang.org/x/net/dns/dnsmessage": false,
		"internal/abi":                           false,
		"crypto/internal/fips140/aes":            false,
		"net/http/internal":                      false,
		"testdata":                               false,
		"archive/tar/testdata":                   false,
		"crypto/md5/_asm":                        false,
		"cmd/compile/internal/ssa/_gen":          false,
		"embed/internal/embedtest/testdata/.hidden": false,
	} {
		if got := isPublic(pkg); got != want {
			t.Errorf("isPublic(%q) = %v; want %v", pkg, got, want)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "std_package_list.go")
	if err := os.WriteFile(path, generate([]string{"weak", "fmt", "internal/abi", "fmt"}), 0o666); err != nil {
		t.Fatal(err)
	}
	got, err := readStdPackageList(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"fmt", "weak"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestPublicPackages(t *testing.T) {
	// Packages from the SDK that are already in the base list or not public
	// are dropped.
	got := publicPackages([]string{"uuid", "fmt", "cmd/go", "bufio", "uuid"}, []string{"fmt"})
	if want := []string{"bufio", "uuid"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestReadPackagesTxt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packages.txt")
	if err := os.WriteFile(path, []byte("archive/tar\r\nbufio\r\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	got, err := readPackagesTxt(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"archive/tar", "bufio"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestListGorootPackages(t *testing.T) {
	goroot := t.TempDir()
	for _, f := range []string{
		"src/fmt/print.go",
		"src/fmt/fmt_test.go",
		"src/onlytests/x_test.go",
		"src/notgo/README",
		"src/image/testdata/pkg/p.go",
		"src/simd/archsimd/simd.go",
	} {
		path := filepath.Join(goroot, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	got, err := listGorootPackages(goroot)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"fmt", "simd/archsimd"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q; want %q", got, want)
	}
}
