// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package generate

// package generate has functionality to implement the `devbox generate` command

import (
	"cmp"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/trace"
	"slices"
	"strings"
	"text/template"

	"al.essio.dev/pkg/shellescape"
	"github.com/samber/lo"
	"go.jetify.com/devbox/internal/boxcli/usererr"
	buildpkg "go.jetify.com/devbox/internal/build"
	"go.jetify.com/devbox/internal/devbox/devopt"
	"go.jetify.com/devbox/internal/devconfig/configfile"
	"go.jetify.com/devbox/internal/searcher"
)

//go:embed tmpl/*
var tmplFS embed.FS

type Options struct {
	Path           string
	RootUser       bool
	IsDevcontainer bool
	Pkgs           []string
	LocalFlakeDirs []string
	// ConfigFileName is the basename of the project's config file
	// (devbox.json or devbox.jsonc) so generated Dockerfiles copy the right
	// one. Defaults to devbox.json when empty.
	ConfigFileName string
}

type devcontainerObject struct {
	Name           string          `json:"name"`
	Build          *build          `json:"build"`
	Customizations *customizations `json:"customizations"`
	RemoteUser     string          `json:"remoteUser"`
}

type build struct {
	Dockerfile string `json:"dockerfile"`
	Context    string `json:"context"`
}

type customizations struct {
	Vscode *vscode `json:"vscode"`
}

type vscode struct {
	Settings   any      `json:"settings"`
	Extensions []string `json:"extensions"`
}

type CreateDockerfileOptions struct {
	ForType    string
	HasInstall bool
	HasBuild   bool
	HasStart   bool
	// Ideally we also support process-compose services as the dockerfile
	// CMD, but I'm currently having trouble getting that to work. Will revisit.
	// HasServices bool
}

func (opts CreateDockerfileOptions) Type() string {
	return cmp.Or(opts.ForType, "dev")
}

func (opts CreateDockerfileOptions) validate() error {
	if opts.Type() == "dev" {
		return nil
	} else if opts.Type() == "prod" {
		if opts.HasStart {
			return nil
		}
		return usererr.New(
			"To generate a prod Dockerfile you must have either 'start' script in " +
				"devbox.json",
		)
	}
	return usererr.New(
		"invalid Dockerfile type. Only 'dev' and 'prod' are supported",
	)
}

// CreateDockerfile creates a Dockerfile in path.
func (g *Options) CreateDockerfile(
	ctx context.Context,
	opts CreateDockerfileOptions,
) error {
	defer trace.StartRegion(ctx, "createDockerfile").End()

	if err := opts.validate(); err != nil {
		return err
	}

	// create dockerfile
	file, err := os.Create(filepath.Join(g.Path, "Dockerfile"))
	if err != nil {
		return err
	}
	defer file.Close()
	path := fmt.Sprintf("tmpl/%s.Dockerfile.tmpl", opts.Type())
	t := template.Must(template.ParseFS(tmplFS, path))
	// write content into file
	return t.Execute(file, map[string]any{
		"IsDevcontainer": g.IsDevcontainer,
		"RootUser":       g.RootUser,
		"LocalFlakeDirs": g.LocalFlakeDirs,
		"ConfigFileName": cmp.Or(g.ConfigFileName, configfile.DefaultName),

		// The following are only used for prod Dockerfile
		"DevboxRunInstall": lo.Ternary(opts.HasInstall, "devbox run install", "echo 'No install script found, skipping'"),
		"DevboxRunBuild":   lo.Ternary(opts.HasBuild, "devbox run build", "echo 'No build script found, skipping'"),
		"Cmd":              fmt.Sprintf("%q, %q, %q", "devbox", "run", "start"),
	})
}

// CreateDevcontainer creates a devcontainer.json in path and writes getDevcontainerContent's output into it
func (g *Options) CreateDevcontainer(ctx context.Context) error {
	defer trace.StartRegion(ctx, "createDevcontainer").End()

	// create devcontainer.json file
	file, err := os.Create(filepath.Join(g.Path, "devcontainer.json"))
	if err != nil {
		return err
	}
	defer file.Close()
	// get devcontainer.json's content
	devcontainerContent := g.getDevcontainerContent()
	devcontainerFileBytes, err := json.MarshalIndent(devcontainerContent, "", "  ")
	if err != nil {
		return err
	}
	// writing devcontainer's content into json file
	_, err = file.Write(devcontainerFileBytes)
	return err
}

func CreateEnvrc(ctx context.Context, opts devopt.EnvrcOpts) error {
	defer trace.StartRegion(ctx, "createEnvrc").End()

	// create .envrc file
	file, err := os.Create(filepath.Join(opts.EnvrcDir, ".envrc"))
	if err != nil {
		return err
	}
	defer file.Close()

	flags := formatEnvArgs(opts.EnvMap)
	if opts.EnvFile != "" {
		flags = append(flags, "--env-file "+shellescape.Quote(opts.EnvFile))
	}

	configDir, err := getRelativePathToConfig(opts.EnvrcDir, opts.ConfigDir)
	if err != nil {
		return err
	}

	t := template.Must(template.ParseFS(tmplFS, "tmpl/envrc.tmpl"))

	// write content into file
	return t.Execute(file, map[string]string{
		"EnvFlag":   strings.Join(flags, " "),
		"ConfigDir": formatConfigDirArg(configDir),
		"DocsURL":   buildpkg.DocsURL("ide-configuration/direnv/"),
	})
}

// Returns the relative path from sourceDir to configDir, or an error if it cannot be determined.
func getRelativePathToConfig(sourceDir, configDir string) (string, error) {
	absConfigDir, err := filepath.Abs(configDir)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path for config dir: %w", err)
	}

	absSourceDir, err := filepath.Abs(sourceDir)
	if err != nil {
		return "", fmt.Errorf("failed to get absolute path for source dir: %w", err)
	}

	// We don't want the path if the config dir is a parent of the envrc dir. This way
	// the config will be found when it recursively searches for it through the parent tree.
	if rel, err := filepath.Rel(absConfigDir, absSourceDir); err == nil &&
		rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", nil
	}

	relPath, err := filepath.Rel(absSourceDir, absConfigDir)
	if err != nil {
		// If a relative path cannot be computed, return the absolute path of configDir
		return absConfigDir, err
	}

	return relPath, nil
}

func (g *Options) getDevcontainerContent() *devcontainerObject {
	// object that gets written in devcontainer.json
	devcontainerContent := &devcontainerObject{
		// For format details, see https://aka.ms/devcontainer.json. For config options, see the README at:
		// https://github.com/microsoft/vscode-dev-containers/tree/v0.245.2/containers/debian
		Name: "Devbox Remote Container",
		Build: &build{
			Dockerfile: "./Dockerfile",
			Context:    "..",
		},
		Customizations: &customizations{
			Vscode: &vscode{
				Settings: map[string]any{
					// Add custom vscode settings for remote environment here
				},
				Extensions: []string{
					"jetpack-io.devbox",
					// Add custom vscode extensions for remote environment here
				},
			},
		},
		RemoteUser: "devbox",
	}
	if g.RootUser {
		devcontainerContent.RemoteUser = "root"
	}

	// match only python3 or python3xx as package names
	py3pattern, err := regexp.Compile(`(python3)$|(python3[0-9]{1,2})$`)
	if err != nil {
		slog.Debug("Failed to compile regex")
		return nil
	}
	for _, pkg := range g.Pkgs {
		// Strip the version from versioned names like python@3.12 or go@latest.
		version := ""
		if name, v, ok := searcher.ParseVersionedPackage(pkg); ok {
			pkg, version = name, v
		}
		if py3pattern.MatchString(pkg) || (pkg == "python" && !strings.HasPrefix(version, "2")) {
			// Setup python3 interpreter path to devbox in the container
			devcontainerContent.Customizations.Vscode.Settings = map[string]any{
				"python.defaultInterpreterPath": "/code/.devbox/nix/profile/default/bin/python3",
			}
			// add python extension if a python3 package is installed
			devcontainerContent.Customizations.Vscode.Extensions = append(devcontainerContent.Customizations.Vscode.Extensions, "ms-python.python")
		}
		if strings.Contains(pkg, "go_1_") || pkg == "go" {
			devcontainerContent.Customizations.Vscode.Extensions = append(devcontainerContent.Customizations.Vscode.Extensions, "golang.go")
		}
		// TODO: add support for other common languages
	}
	return devcontainerContent
}

func EnvrcContent(w io.Writer, envFlags devopt.EnvFlags, configDir string) error {
	tmpl := template.Must(template.ParseFS(tmplFS, "tmpl/envrcContent.tmpl"))
	envFlag := ""
	for _, arg := range formatEnvArgs(envFlags.EnvMap) {
		envFlag += arg + " "
	}
	// Quote turns "" into "''", which the template would treat as set.
	envFile := ""
	if envFlags.EnvFile != "" {
		envFile = shellescape.Quote(envFlags.EnvFile)
	}

	return tmpl.Execute(w, map[string]string{
		"EnvFlag":   envFlag,
		"EnvFile":   envFile,
		"ConfigDir": formatConfigDirArg(configDir),
		"DocsURL":   buildpkg.DocsURL("ide-configuration/direnv/"),
	})
}

// formatEnvArgs returns one shell-quoted --env argument per variable, sorted by
// name so that generating the file again gives the same output.
func formatEnvArgs(envMap map[string]string) []string {
	args := []string{}
	for _, k := range slices.Sorted(maps.Keys(envMap)) {
		args = append(args, "--env "+shellescape.Quote(k+"="+envMap[k]))
	}
	return args
}

func formatConfigDirArg(configDir string) string {
	if configDir == "" {
		return ""
	}

	return "--config " + shellescape.Quote(configDir)
}
