// Copyright 2024 Jetify Inc. and contributors. All rights reserved.
// Use of this source code is governed by the license in the LICENSE file.

package boxcli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/AlecAivazis/survey/v2"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"go.jetify.com/devbox/internal/devconfig"
	"go.jetify.com/devbox/internal/envir"
	"go.jetify.com/devbox/internal/skill"
	"go.jetify.com/devbox/internal/ux"
)

const (
	skillScopeProject = "project"
	skillScopeUser    = "user"
	skillScopeAll     = "all"
)

type skillCmdFlags struct {
	config pathFlag
	scope  string
	force  bool
}

func skillCmd() *cobra.Command {
	command := &cobra.Command{
		Use:   "skill",
		Short: "Manage the devbox skill for AI coding agents",
		Long: "Manage the devbox skill for AI coding agents.\n\n" +
			"The skill is an Agent Skills SKILL.md (https://agentskills.io) that " +
			"teaches agents such as Claude Code, Codex, Cursor, Copilot and Gemini " +
			"to run commands through devbox in projects that have a devbox.json, " +
			"and how to add packages, use plugins and services, and fix native " +
			"library issues.\n\n" +
			"Project installs write to .agents/skills/devbox and " +
			".claude/skills/devbox in the project root; commit them so every " +
			"agent working in the repo uses devbox. User installs write the " +
			"same paths under your home directory.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	command.AddCommand(skillInstallCmd())
	command.AddCommand(skillUninstallCmd())
	command.AddCommand(skillShowCmd())
	command.AddCommand(skillStatusCmd())
	return command
}

func skillInstallCmd() *cobra.Command {
	flags := &skillCmdFlags{}
	command := &cobra.Command{
		Use:   "install",
		Short: "Install the devbox skill for this project and your user",
		Example: "\n  devbox skill install                 # project and user" +
			"\n  devbox skill install --scope project # only this project" +
			"\n  devbox skill install --scope user    # only your user",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillCmd(cmd, flags, skill.Install)
		},
	}
	flags.register(command)
	command.Flags().BoolVarP(
		&flags.force, "force", "f", false,
		"overwrite an existing devbox SKILL.md even if devbox didn't create it",
	)
	return command
}

func skillUninstallCmd() *cobra.Command {
	flags := &skillCmdFlags{}
	command := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the devbox skill from this project and your user",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSkillCmd(cmd, flags, skill.Uninstall)
		},
	}
	flags.register(command)
	command.Flags().BoolVarP(
		&flags.force, "force", "f", false,
		"remove the devbox SKILL.md even if devbox didn't create it",
	)
	return command
}

func skillShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Print the devbox skill",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), skill.Content())
			return err
		},
	}
}

func skillStatusCmd() *cobra.Command {
	flags := &skillCmdFlags{}
	command := &cobra.Command{
		Use:   "status",
		Short: "Show whether the devbox skill is installed and up to date",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			scopes, err := flags.scopes()
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			for _, scope := range scopes {
				root, err := skillRoot(cmd, flags, scope)
				if err != nil {
					return err
				}
				if scope == skill.ScopeProject && root == "" {
					continue
				}
				installed, err := skill.Check(scope, root)
				if err != nil {
					return err
				}
				for _, in := range installed {
					fmt.Fprintf(w, "%-9s %s\n", in.State, displayPath(in.Path))
				}
			}
			fmt.Fprintf(w, "\nThis devbox has skill version %d.\n", skill.Version)
			return nil
		},
	}
	flags.register(command)
	return command
}

func (f *skillCmdFlags) register(cmd *cobra.Command) {
	f.config.register(cmd)
	cmd.Flags().StringVarP(
		&f.scope, "scope", "s", skillScopeAll,
		"where to install: project, user, or all",
	)
}

type skillAction func(scope skill.Scope, root string, force bool) ([]skill.Result, error)

func runSkillCmd(cmd *cobra.Command, flags *skillCmdFlags, action skillAction) error {
	scopes, err := flags.scopes()
	if err != nil {
		return err
	}
	for _, scope := range scopes {
		root, err := skillRoot(cmd, flags, scope)
		if err != nil {
			return err
		}
		if scope == skill.ScopeProject && root == "" {
			continue
		}
		results, err := action(scope, root, flags.force)
		printSkillResults(cmd.ErrOrStderr(), results)
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *skillCmdFlags) scopes() ([]skill.Scope, error) {
	switch f.scope {
	case skillScopeProject:
		return []skill.Scope{skill.ScopeProject}, nil
	case skillScopeUser:
		return []skill.Scope{skill.ScopeUser}, nil
	case skillScopeAll:
		return []skill.Scope{skill.ScopeProject, skill.ScopeUser}, nil
	default:
		return nil, fmt.Errorf("invalid --scope %q (must be project, user or all)", f.scope)
	}
}

// skillRoot returns the project root for ScopeProject. It returns "" (and
// warns) when there's no devbox.json and the user didn't ask for the project
// scope explicitly.
func skillRoot(cmd *cobra.Command, flags *skillCmdFlags, scope skill.Scope) (string, error) {
	if scope != skill.ScopeProject {
		return "", nil
	}
	root, err := findProjectRoot(flags.config.path)
	if errors.Is(err, devconfig.ErrNotFound) && flags.scope == skillScopeAll {
		ux.Fwarningf(cmd.ErrOrStderr(),
			"No devbox.json found, skipping the project skill. Run `devbox init` to create a project.\n")
		return "", nil
	}
	return root, err
}

func findProjectRoot(path string) (string, error) {
	if path == "" {
		path = "."
	}
	cfg, err := devconfig.Find(path)
	if err != nil {
		return "", err
	}
	return filepath.Dir(cfg.Root.AbsRootPath), nil
}

func printSkillResults(w io.Writer, results []skill.Result) {
	for _, result := range results {
		path := displayPath(result.Path)
		switch result.Status {
		case skill.StatusSkipped:
			ux.Fwarningf(w, "%s was not created by devbox, leaving it alone (use --force to replace it)\n", path)
		case skill.StatusNewer:
			ux.Fwarningf(w, "%s is from a newer version of devbox, leaving it alone "+
				"(upgrade devbox, or use --force to downgrade it)\n", path)
		case skill.StatusNotFound:
			// Nothing to report.
		default:
			fmt.Fprintf(w, "%s %s\n", result.Status, path)
		}
	}
}

// displayPath shortens path relative to the working directory or home
// directory so output is easier to read.
func displayPath(path string) string {
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, path); err == nil && filepath.IsLocal(rel) {
			return rel
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
			return filepath.Join("~", rel)
		}
	}
	return path
}

// promptInstallSkill asks whether to install the devbox skill after `devbox
// init`. It does nothing when the terminal isn't interactive.
func promptInstallSkill(cmd *cobra.Command, projectDir string) error {
	if envir.IsCI() || !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		return nil
	}
	const (
		optAll     = "Yes, for this project and my user (recommended)"
		optProject = "Only this project"
		optNo      = "No"
	)
	answer := ""
	err := survey.AskOne(&survey.Select{
		Message: "Install the devbox skill so AI coding agents use devbox in this project?",
		Options: []string{optAll, optProject, optNo},
		Default: optAll,
	}, &answer)
	if err != nil {
		// Treat Ctrl-C or a broken prompt as "no" so init itself still succeeds.
		answer = optNo
	}

	var scopes []skill.Scope
	switch answer {
	case optAll:
		scopes = []skill.Scope{skill.ScopeProject, skill.ScopeUser}
	case optProject:
		scopes = []skill.Scope{skill.ScopeProject}
	default:
		fmt.Fprintln(cmd.ErrOrStderr(), "You can install it later with `devbox skill install`.")
		return nil
	}
	return installSkill(cmd, projectDir, scopes)
}

func installSkill(cmd *cobra.Command, projectDir string, scopes []skill.Scope) error {
	for _, scope := range scopes {
		results, err := skill.Install(scope, projectDir, false)
		printSkillResults(cmd.ErrOrStderr(), results)
		if err != nil {
			return err
		}
	}
	return nil
}

// refreshSkill keeps installed copies of the devbox skill current. It runs
// before commands that set up the devbox environment:
//
//   - Outdated user-level copies are rewritten, since they belong to the user
//     and aren't committed anywhere.
//   - Outdated project copies are committed to the repo, so devbox only prints
//     a hint for them, and only from interactive commands. `devbox run` stays
//     quiet because agents parse its output.
//
// It never fails the command it runs before.
func refreshSkill(cmd *cobra.Command) {
	if envir.IsCI() {
		return
	}
	// Only the top-level commands. `devbox skill install` and `devbox global
	// run` share these names but aren't project environment commands.
	if cmd.Parent() == nil || cmd.Parent().HasParent() {
		return
	}
	switch cmd.Name() {
	case "run", "shell", "install":
	default:
		return
	}

	if installed, err := skill.Check(skill.ScopeUser, ""); err == nil && hasState(installed, skill.StateOutdated) {
		results, _ := skill.Install(skill.ScopeUser, "", false)
		for _, result := range results {
			if result.Status == skill.StatusUpdated {
				ux.Finfof(cmd.ErrOrStderr(), "Updated the devbox skill in %s\n", displayPath(result.Path))
			}
		}
	}

	if cmd.Name() == "run" {
		return
	}
	path := ""
	if f := cmd.Flags().Lookup("config"); f != nil {
		path = f.Value.String()
	}
	root, err := findProjectRoot(path)
	if err != nil {
		return
	}
	if installed, err := skill.Check(skill.ScopeProject, root); err == nil && hasState(installed, skill.StateOutdated) {
		ux.Finfof(cmd.ErrOrStderr(),
			"This project's devbox skill is outdated. Run `devbox skill install --scope project` to update it.\n")
	}
}

func hasState(installed []skill.Installed, state skill.State) bool {
	for _, in := range installed {
		if in.State == state {
			return true
		}
	}
	return false
}
