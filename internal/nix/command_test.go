package nix

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGitHubTokenConfig(t *testing.T) {
	if got := githubTokenConfig(""); got != "" {
		t.Errorf("got config %q for an empty token, want none", got)
	}
	if got, want := githubTokenConfig("ghp_SECRETTOKEN"), "access-tokens = github.com=ghp_SECRETTOKEN"; got != want {
		t.Errorf("got config %q, want %q", got, want)
	}
}

func TestGitHubTokenNotInCommandError(t *testing.T) {
	for _, arg := range Default.ExtraArgs.StringSlice() {
		if strings.Contains(arg, "access-tokens") {
			t.Errorf("Default.ExtraArgs sets access-tokens on the command line: %s", Default.ExtraArgs)
		}
	}

	falsePath, err := exec.LookPath("false")
	if err != nil {
		t.Skip("false not found in $PATH")
	}
	n := &Nix{
		Path:        falsePath,
		ExtraArgs:   Default.ExtraArgs,
		ExtraConfig: githubTokenConfig("ghp_SECRETTOKEN"),
	}
	err = n.Command("flake", "metadata").Run(t.Context())
	if err == nil {
		t.Fatal("got nil error, want error")
	}
	if strings.Contains(err.Error(), "ghp_SECRETTOKEN") {
		t.Errorf("command error contains the GitHub token: %v", err)
	}
}
