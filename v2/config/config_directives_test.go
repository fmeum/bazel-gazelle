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

package config

import (
	"context"
	"testing"

	"github.com/bazel-contrib/bazel-gazelle/v2/rule"
)

func configureForTest(t *testing.T, c *Config, content string) error {
	t.Helper()
	f, err := rule.LoadData("BUILD.bazel", "", []byte(content))
	if err != nil {
		t.Fatalf("loading build data: %v", err)
	}
	cc := &CommonConfigurer{}
	return cc.Configure(context.Background(), ConfigureArgs{Config: c, Rel: "", File: f})
}

func TestNonEmptyAttrsDirective(t *testing.T) {
	c := New()
	content := "# gazelle:non_empty_attrs go_sqlc_library queries schema\n" +
		"# gazelle:non_empty_attrs go_sqlc_library extra\n"
	if err := configureForTest(t, c, content); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	got := c.KindsNonEmptyAttrs["go_sqlc_library"]
	want := map[string]bool{"queries": true, "schema": true, "extra": true}
	if len(got) != len(want) {
		t.Fatalf("KindsNonEmptyAttrs[go_sqlc_library] = %v, want %v", got, want)
	}
	for k := range want {
		if !got[k] {
			t.Errorf("KindsNonEmptyAttrs[go_sqlc_library] missing %q; got %v", k, got)
		}
	}
}

func TestNonEmptyAttrsDirectiveErrors(t *testing.T) {
	for _, tc := range []struct {
		desc, value string
	}{
		{desc: "no args", value: "# gazelle:non_empty_attrs\n"},
		{desc: "kind only", value: "# gazelle:non_empty_attrs go_sqlc_library\n"},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			if err := configureForTest(t, New(), tc.value); err == nil {
				t.Fatalf("expected error for %q, got nil", tc.value)
			}
		})
	}
}

func TestNonEmptyAttrsDirectiveCloneIsolation(t *testing.T) {
	parent := New()
	if err := configureForTest(t, parent, "# gazelle:non_empty_attrs go_sqlc_library queries\n"); err != nil {
		t.Fatalf("Configure parent: %v", err)
	}
	// A child directory adds another attribute; the parent must not be affected.
	child := parent.Clone()
	if err := configureForTest(t, child, "# gazelle:non_empty_attrs go_sqlc_library schema\n"); err != nil {
		t.Fatalf("Configure child: %v", err)
	}
	if parent.KindsNonEmptyAttrs["go_sqlc_library"]["schema"] {
		t.Errorf("child directive leaked into parent config: %v", parent.KindsNonEmptyAttrs["go_sqlc_library"])
	}
	if !child.KindsNonEmptyAttrs["go_sqlc_library"]["queries"] || !child.KindsNonEmptyAttrs["go_sqlc_library"]["schema"] {
		t.Errorf("child config missing inherited/added attrs: %v", child.KindsNonEmptyAttrs["go_sqlc_library"])
	}
}
