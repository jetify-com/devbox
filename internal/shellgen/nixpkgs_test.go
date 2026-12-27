// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package shellgen

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"go.jetify.com/devbox/internal/envir"
)

type trackingBody struct {
	io.Reader
	closed bool
}

func (b *trackingBody) Close() error {
	b.closed = true
	return nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestNixpkgsMirrorURLClosesResponseBody(t *testing.T) {
	t.Setenv(envir.DevboxCache, "https://mirror.example")
	body := &trackingBody{Reader: strings.NewReader("")}
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       body,
				Request:    req,
			}, nil
		}),
	}
	oldClient := nixpkgsHTTPClient
	nixpkgsHTTPClient = client
	defer func() { nixpkgsHTTPClient = oldClient }()

	got := nixpkgsMirrorURL("abcdef")
	want := "https://mirror.example/nixos/nixpkgs/archive/abcdef.tar.gz"
	if got != want {
		t.Fatalf("nixpkgsMirrorURL() = %q, want %q", got, want)
	}
	if !body.closed {
		t.Fatal("nixpkgsMirrorURL() did not close the HEAD response body")
	}
}

func TestNixpkgsMirrorURLRejectsMissingArchive(t *testing.T) {
	t.Setenv(envir.DevboxCache, "https://mirror.example")
	body := &trackingBody{Reader: strings.NewReader("")}
	client := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       body,
				Request:    req,
			}, nil
		}),
	}
	oldClient := nixpkgsHTTPClient
	nixpkgsHTTPClient = client
	defer func() { nixpkgsHTTPClient = oldClient }()

	if got := nixpkgsMirrorURL("abcdef"); got != "" {
		t.Fatalf("nixpkgsMirrorURL() = %q, want empty string", got)
	}
	if !body.closed {
		t.Fatal("nixpkgsMirrorURL() did not close the HEAD response body")
	}
}
