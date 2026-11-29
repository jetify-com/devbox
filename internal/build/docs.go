// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package build

import "strings"

// DocsBaseURL is the root of the Devbox documentation site. Every docs link
// that devbox prints or writes into user files is built from it, so when the
// docs move this is the only line that needs to change.
//
// The doubled "/docs/docs/" is temporary; see the PR that introduced this
// constant for context.
const DocsBaseURL = "https://www.jetify.com/docs/docs/devbox"

// DocsURL returns the full URL for a page of the Devbox docs. path is relative
// to the docs root, for example "ide-configuration/direnv/".
func DocsURL(path string) string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return DocsBaseURL + "/"
	}
	return DocsBaseURL + "/" + path
}
