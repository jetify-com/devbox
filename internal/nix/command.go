package nix

import "os"

func init() {
	Default.ExtraArgs = Args{
		"--extra-experimental-features", "ca-derivations",
		"--option", "experimental-features", "nix-command flakes fetch-closure",
	}

	// Retry commands that fail because of a flaky network, such as a
	// truncated nixpkgs tarball download.
	Default.MaxAttempts = 3

	// Add GitHub access token if available to avoid rate limiting
	// This is a backup in case the config file isn't picked up properly
	Default.ExtraConfig = githubTokenConfig(os.Getenv("GITHUB_TOKEN"))
}

// githubTokenConfig returns the Nix config that sets token as the access token
// for github.com, or "" if token is empty. It's passed through NIX_CONFIG
// instead of --option so that the token stays out of the command line, which
// shows up in nix error messages, debug logs, telemetry and the process list.
func githubTokenConfig(token string) string {
	if token == "" {
		return ""
	}
	return "access-tokens = github.com=" + token
}

func appendArgs[E any](args Args, new []E) Args {
	for _, elem := range new {
		args = append(args, elem)
	}
	return args
}

func allowUnfreeEnv(curEnv []string) []string {
	return append(curEnv, "NIXPKGS_ALLOW_UNFREE=1")
}

func allowInsecureEnv(curEnv []string) []string {
	return append(curEnv, "NIXPKGS_ALLOW_INSECURE=1")
}
