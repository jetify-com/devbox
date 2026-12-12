// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package build

import "testing"

func TestDocsURL(t *testing.T) {
	tests := map[string]string{
		"":                           DocsBaseURL + "/",
		"ide-configuration/direnv/":  DocsBaseURL + "/ide-configuration/direnv/",
		"/ide-configuration/direnv/": DocsBaseURL + "/ide-configuration/direnv/",
	}
	for in, want := range tests {
		if got := DocsURL(in); got != want {
			t.Errorf("DocsURL(%q) = %q, want %q", in, got, want)
		}
	}
}
