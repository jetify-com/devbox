// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package configfile

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/tailscale/hujson"
	"go.jetify.com/devbox/internal/boxcli/usererr"
	"go.jetify.com/devbox/internal/cachehash"
	"go.jetify.com/devbox/internal/devbox/shellcmd"
)

const (
	DefaultName = "devbox.json"
	// AltName is an alternate config filename that devbox also recognizes.
	// devbox.json already permits comments (it is parsed as JSONC), but
	// editors and GitHub diffs flag comments in a .json file as errors. Naming
	// the file devbox.jsonc lets those tools highlight it correctly without any
	// extra configuration. See https://github.com/jetify-com/devbox/issues/2602
	AltName = "devbox.jsonc"
)

// ValidNames are the config filenames devbox recognizes, in the order they are
// searched for within a directory. devbox.json is listed first so it wins when
// a directory happens to contain both files.
var ValidNames = []string{DefaultName, AltName}

// ConfigFile defines a devbox environment as JSON.
type ConfigFile struct {
	// AbsRootPath is the absolute path to the devbox.json or plugin.json file
	// it will not be set for github plugins.
	AbsRootPath string `json:"-"`

	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`

	// DevboxVersion constrains which devbox versions can be used with this
	// project and what happens when the running version doesn't match.
	DevboxVersion *DevboxVersion `json:"devbox_version,omitempty"`

	// PackagesMutator is the slice of Nix packages that devbox makes available in
	// its environment. Deliberately do not omitempty.
	PackagesMutator PackagesMutator `json:"packages"`

	// Env allows specifying env variables
	Env map[string]string `json:"env,omitempty"`

	// EnvFrom is the path to a .env file to load env variables from.
	EnvFrom string `json:"env_from,omitempty"`

	// InitHookField contains commands that will run at shell startup. It is the
	// modern, top-level replacement for the deprecated shell.init_hook field.
	InitHookField *shellcmd.Commands `json:"init_hook,omitempty"`

	// ScriptsField is a set of named scripts. It is the modern, top-level
	// replacement for the deprecated shell.scripts field.
	ScriptsField map[string]*shellcmd.Commands `json:"scripts,omitempty"`

	// Shell configures the devbox shell environment.
	//
	// Deprecated: init_hook and scripts are now top-level fields. The nested
	// "shell" object is still accepted for backward compatibility but will be
	// removed in an upcoming version. Run `devbox config fmt` to migrate.
	Shell *shellConfig `json:"shell,omitempty"`

	// Aliases contains shell aliases that are set up when entering the devbox
	// shell. They are injected after the init hook is sourced, so they can rely
	// on anything the init hook sets up. The map key is the alias name and the
	// value is the command it expands to. Aliases use the current shell's
	// builtin `alias` command and work in bash, zsh, and fish.
	Aliases map[string]string `json:"aliases,omitempty"`
	// Nixpkgs specifies the repository to pull packages from
	// Deprecated: Versioned packages don't need this
	Nixpkgs *NixpkgsConfig `json:"nixpkgs,omitempty"`

	// Reserved to allow including other config files. Proposed format is:
	// path: for local files
	// https:// for remote files
	// plugin: for built-in plugins
	// This is a similar format to nix inputs
	Include []string `json:"include,omitempty"`

	ast *configAST
}

type shellConfig struct {
	// InitHook contains commands that will run at shell startup.
	InitHook *shellcmd.Commands            `json:"init_hook,omitempty"`
	Scripts  map[string]*shellcmd.Commands `json:"scripts,omitempty"`
}

type NixpkgsConfig struct {
	Commit string `json:"commit,omitempty"`
}

// Stage contains a subset of fields from plansdk.Stage
type Stage struct {
	Command string `json:"command"`
}

func (c *ConfigFile) Bytes() []byte {
	b := c.ast.root.Pack()
	return bytes.ReplaceAll(b, []byte("\t"), []byte("  "))
}

func (c *ConfigFile) Hash() (string, error) {
	if c.ast == nil {
		return cachehash.JSON(c)
	}
	ast := c.ast.root.Clone()
	ast.Minimize()
	return cachehash.Bytes(ast.Pack()), nil
}

// nonNixFields are the top-level devbox.json fields that devbox only reads
// after the Nix environment has been built. None of them end up in the
// generated flake, the `nix print-dev-env` output, or the Nix profile:
//
//   - env, env_from: merged into the environment by Devbox.computeEnv on
//     every run.
//   - shell (init_hook and scripts): written to .devbox/gen/scripts by
//     shellgen.WriteScriptsToFiles.
//   - aliases: read when starting a shell or running a command.
//   - name, description, $schema: metadata.
//   - devbox_version: read by vercheck. The state file already records the
//     running Devbox version separately.
//
// Any field not listed here (including unknown fields) is treated as a Nix
// input.
var nonNixFields = []string{
	"$schema",
	"aliases",
	"description",
	"devbox_version",
	"env",
	"env_from",
	"name",
	"shell",
}

// NixHash is like Hash, but it ignores fields that don't affect the Nix
// environment (see nonNixFields). Two configs with the same NixHash produce
// the same flake, print-dev-env output and Nix profile.
func (c *ConfigFile) NixHash() (string, error) {
	if c.ast == nil {
		nixOnly := *c
		nixOnly.Name = ""
		nixOnly.Description = ""
		nixOnly.DevboxVersion = nil
		nixOnly.Env = nil
		nixOnly.EnvFrom = ""
		nixOnly.Shell = nil
		nixOnly.Aliases = nil
		return cachehash.JSON(&nixOnly)
	}
	ast := c.ast.root.Clone()
	if obj, ok := ast.Value.(*hujson.Object); ok {
		obj.Members = slices.DeleteFunc(obj.Members, func(m hujson.ObjectMember) bool {
			name, ok := m.Name.Value.(hujson.Literal)
			return ok && slices.Contains(nonNixFields, name.String())
		})
	}
	ast.Minimize()
	return cachehash.Bytes(ast.Pack()), nil
}

func (c *ConfigFile) Equals(other *ConfigFile) bool {
	hash1, _ := c.Hash()
	hash2, _ := other.Hash()
	return hash1 == hash2
}

func (c *ConfigFile) NixPkgsCommitHash() string {
	if c == nil || c.Nixpkgs == nil {
		return ""
	}
	return c.Nixpkgs.Commit
}

func (c *ConfigFile) InitHook() *shellcmd.Commands {
	if c == nil {
		return &shellcmd.Commands{}
	}
	if c.InitHookField != nil {
		return c.InitHookField
	}
	// Fall back to the deprecated shell.init_hook for backward compatibility.
	if c.Shell != nil && c.Shell.InitHook != nil {
		return c.Shell.InitHook
	}
	return &shellcmd.Commands{}
}

// UsesDeprecatedShellField reports whether the config nests init_hook and/or
// scripts inside the deprecated top-level "shell" object.
func (c *ConfigFile) UsesDeprecatedShellField() bool {
	return c != nil && c.Shell != nil
}

// MigrateShell moves the deprecated shell.init_hook and shell.scripts fields up
// to the top level and removes the "shell" object. Fields that already exist at
// the top level take precedence and are not overwritten. It updates both the
// parsed struct and the underlying AST so the change is preserved on save.
func (c *ConfigFile) MigrateShell() {
	if c == nil || c.Shell == nil {
		return
	}
	if c.Shell.InitHook != nil && c.InitHookField == nil {
		c.InitHookField = c.Shell.InitHook
	}
	for name, cmds := range c.Shell.Scripts {
		if c.ScriptsField == nil {
			c.ScriptsField = map[string]*shellcmd.Commands{}
		}
		if _, ok := c.ScriptsField[name]; !ok {
			c.ScriptsField[name] = cmds
		}
	}
	c.Shell = nil
	if c.ast != nil {
		c.ast.migrateShellToTopLevel()
	}
}

// FileName returns the base name of the config file (e.g. "devbox.json" or
// "devbox.jsonc"). It preserves whatever name the config was loaded from so
// that saving writes back to the same file. It falls back to [DefaultName] when
// the config has no on-disk path (for example, a config loaded from a URL).
func (c *ConfigFile) FileName() string {
	if c.AbsRootPath != "" {
		return filepath.Base(c.AbsRootPath)
	}
	return DefaultName
}

// SaveTo writes the config into the directory dir, using the config's original
// filename (see [ConfigFile.FileName]).
func (c *ConfigFile) SaveTo(dir string) error {
	return os.WriteFile(filepath.Join(dir, c.FileName()), c.Bytes(), 0o644)
}

// Save writes the config back to the file at AbsRootPath.
//
// TODO: Can we remove SaveTo and just use Save()?
func (c *ConfigFile) Save() error {
	if c.AbsRootPath == "" {
		return errors.New("cannot save config: no file path")
	}
	return c.SaveTo(filepath.Dir(c.AbsRootPath))
}

// Get returns the package with the given versionedName
func (c *ConfigFile) GetPackage(versionedName string) (*Package, bool) {
	name, version := parseVersionedName(versionedName)
	i := c.PackagesMutator.index(name, version)
	if i == -1 {
		return nil, false
	}
	return &c.PackagesMutator.collection[i], true
}

// TopLevelPackages returns the packages in the config file, but not the included ones.
// Semi-awkwardly named to avoid confusion with the Packages method on Config.
func (c *ConfigFile) TopLevelPackages() []Package {
	return c.PackagesMutator.collection
}

func LoadBytes(b []byte) (*ConfigFile, error) {
	jsonb, err := hujson.Standardize(slices.Clone(b))
	if err != nil {
		return nil, err
	}

	ast, err := parseConfig(b)
	if err != nil {
		return nil, err
	}
	cfg := &ConfigFile{
		PackagesMutator: PackagesMutator{ast: ast},
		ast:             ast,
	}
	if err := json.Unmarshal(jsonb, cfg); err != nil {
		return nil, err
	}
	return cfg, validateConfig(cfg)
}

func validateConfig(cfg *ConfigFile) error {
	fns := []func(cfg *ConfigFile) error{
		ValidateNixpkg,
		validateScripts,
		validateAliases,
		validateDevboxVersion,
	}

	for _, fn := range fns {
		if err := fn(cfg); err != nil {
			return err
		}
	}
	return nil
}

var whitespace = regexp.MustCompile(`\s`)

func validateScripts(cfg *ConfigFile) error {
	scripts := cfg.Scripts()
	for name := range scripts {
		if strings.TrimSpace(name) == "" {
			return errors.New("cannot have script with empty name in devbox.json")
		}
		if whitespace.MatchString(name) {
			return errors.Errorf(
				"cannot have script name with whitespace in devbox.json: %s", name,
			)
		}
		if strings.TrimSpace(scripts[name].String()) == "" {
			return errors.Errorf(
				"cannot have an empty script body in devbox.json: %s", name,
			)
		}
	}
	return nil
}

func validateAliases(cfg *ConfigFile) error {
	for name, command := range cfg.Aliases {
		if strings.TrimSpace(name) == "" {
			return errors.New("cannot have alias with empty name in devbox.json")
		}
		if whitespace.MatchString(name) {
			return errors.Errorf(
				"cannot have alias name with whitespace in devbox.json: %s", name,
			)
		}
		if strings.TrimSpace(command) == "" {
			return errors.Errorf(
				"cannot have an empty alias command in devbox.json: %s", name,
			)
		}
	}
	return nil
}

func ValidateNixpkg(cfg *ConfigFile) error {
	hash := cfg.NixPkgsCommitHash()
	if hash == "" {
		return nil
	}

	const commitLength = 40
	if len(hash) != commitLength {
		return usererr.New(
			"Expected nixpkgs.commit to be of length %d but it has length %d",
			commitLength,
			len(hash),
		)
	}
	return nil
}
