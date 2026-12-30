package nix

import (
	"testing"

	"golang.org/x/exp/maps"
)

func TestParseStorePathFromInstallableOutput(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected map[string]bool
	}{
		{
			name: "go-basic-nix-2-20-1",
			// snipped the actual output for brevity. We mainly care about the first key in the JSON.
			input: `{"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0":{"deriver":"/nix/store/clr3bm8njqysvyw4r4x4xmldhz4knrff-go-1.22.0.drv"}}`,
			expected: map[string]bool{
				"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0": true,
			},
		},
		{
			name: "go-basic-nix-2-20-1",
			// snipped the actual output for brevity. We mainly care about the first key in the JSON.
			input: `{"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0":null}`,
			expected: map[string]bool{
				"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0": false,
			},
		},
		{
			name:  "go-basic-nix-2-17-0",
			input: `[{"path":"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0"}]`,
			expected: map[string]bool{
				"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0": false,
			},
		},
		{
			name:  "go-basic-nix-2-17-0",
			input: `[{"path":"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0", "valid": true}]`,
			expected: map[string]bool{
				"/nix/store/fgkl3qk8p5hnd07b0dhzfky3ys5gxjmq-go-1.22.0": true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			actual, err := parseStorePathFromInstallableOutput([]byte(tc.input))
			if err != nil {
				t.Errorf("Expected no error but got error: %s", err)
			}
			if !maps.Equal(tc.expected, actual) {
				t.Errorf("Expected store path %v but got %v", tc.expected, actual)
			}
		})
	}
}

func TestParseBuildOutputs(t *testing.T) {
	const store = "/nix/store/00000000000000000000000000000000-"
	tests := []struct {
		name   string
		output string
		want   map[string]string
	}{
		{
			name:   "selected outputs",
			output: `[{"drvPath":"` + store + `prometheus-3.1.0.drv","outputs":{"cli":"` + store + `prometheus-3.1.0-cli","out":"` + store + `prometheus-3.1.0"}}]`,
			want:   map[string]string{"cli": store + "prometheus-3.1.0-cli", "out": store + "prometheus-3.1.0"},
		},
		{
			// The store path alone looks like an output named "rc1".
			name:   "version that looks like an output",
			output: `[{"drvPath":"` + store + `foo-1.0-rc1.drv","outputs":{"out":"` + store + `foo-1.0-rc1"}}]`,
			want:   map[string]string{"out": store + "foo-1.0-rc1"},
		},
		{name: "no results", output: `[]`, want: map[string]string{}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseBuildOutputs([]byte(test.output))
			if err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, test.want) {
				t.Errorf("parseBuildOutputs() = %v, want %v", got, test.want)
			}
		})
	}

	if _, err := parseBuildOutputs([]byte("not json")); err == nil {
		t.Error("parseBuildOutputs() with invalid JSON succeeded, want an error")
	}
}

func TestParsePrefetchStorePath(t *testing.T) {
	out := `{"hash":"sha256-abc=","locked":{"owner":"NixOS","repo":"nixpkgs","type":"github"},"original":{"type":"github"},"storePath":"/nix/store/abc-source"}`
	got, err := parsePrefetchStorePath([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if want := "/nix/store/abc-source"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := parsePrefetchStorePath([]byte(`{}`)); err == nil {
		t.Error("got nil error for output without storePath")
	}
	if _, err := parsePrefetchStorePath([]byte(`not json`)); err == nil {
		t.Error("got nil error for non-JSON output")
	}
}
