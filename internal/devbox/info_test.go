package devbox

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go.jetify.com/devbox/internal/envir"
	"go.jetify.com/devbox/internal/searcher"
)

func TestPackageInfo(t *testing.T) {
	const pkg = "example-package"

	for _, test := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "found", status: http.StatusOK, body: `{"name":"example-package","version":"1.2.3","summary":"Example summary"}`},
		{name: "not found", status: http.StatusNotFound},
		{name: "service unavailable", status: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/resolve" || r.URL.Query().Get("name") != pkg {
					t.Errorf("unexpected request: %s", r.URL)
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}))
			t.Cleanup(server.Close)
			t.Setenv(envir.DevboxSearchHost, server.URL)

			info, err := PackageInfo(t.Context(), pkg, false)
			switch test.status {
			case http.StatusOK:
				require.NoError(t, err)
				require.Equal(t, "example-package 1.2.3\nExample summary\n", info)
			case http.StatusNotFound:
				require.ErrorIs(t, err, searcher.ErrNotFound)
				require.ErrorContains(t, err, `Package "example-package" not found`)
				require.Empty(t, info)
			default:
				require.ErrorIs(t, err, searcher.ErrUnavailable)
				require.NotContains(t, err.Error(), "not found")
				require.Empty(t, info)
			}
		})
	}
}
