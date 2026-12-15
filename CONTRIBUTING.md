# Contributing

When contributing to this repository, please describe the change you wish to
make via a related issue, or a pull request.

Please note we have a [code of conduct](CODE_OF_CONDUCT.md), please follow it in
all your interactions with the project.

## Setting Up Development Environment

Before making any changes to the source code (documentation excluded) make sure
you have installed all the required tools.

### With Devbox

The easiest way to develop Devbox is with Devbox!

1. Install Devbox:

       curl -fsSL https://raw.githubusercontent.com/jetify-com/devbox/main/install.sh | bash

2. Clone this repository:

       git clone https://github.com/jetify-com/devbox.git go.jetify.com/devbox
       cd go.jetify.com/devbox

3. Build the Devbox CLI. If you don't have Nix installed, Devbox will
   automatically install it for you before building:

       devbox run build

4. Start a development shell using your build of Devbox:

       dist/devbox shell

Tip: you can also start VSCode from inside your Devbox shell with
`devbox run code`.

- If you encounter an error similar to: `line 3: command 'code' not found`, it
  means you do not have the Visual Studio Code "Shell Command" installed. Follow
  the official guide at https://code.visualstudio.com/docs/setup/mac. Please
  refer to the section under: "Launching from the command line".

### Setting up the Environment Without Devbox

If you are unable to install or use Devbox, you can manually replicate the
environment by following the steps below.

1. Install Nix Package Manager. We recommend using the
   [Determinate Systems installer](https://github.com/DeterminateSystems/nix-installer):

       curl --proto '=https' --tlsv1.2 -sSf -L https://install.determinate.systems/nix | sh -s -- install

   Alternatively, you can also use
   [the official installer](https://nixos.org/download.html).

2. Install [Go](https://go.dev/doc/install) (current version: 1.20)

3. Clone this repository and build Devbox:

       git clone https://github.com/jetify-com/devbox.git go.jetify.com/devbox
       cd go.jetify.com/devbox
       go build ./cmd/devbox
       ./devbox run -- echo hello, world

## Pull Request Process

1. For new features or non-trivial changes, consider first filing an issue to
   discuss what changes you intend to make. This will let us help you with
   implementation details and to make sure we don't duplicate any work.
2. Ensure any new feature or functionality includes tests to verify its
   correctness.
3. Run `devbox run lint` and `devbox run test`.
4. Run `go mod tidy` if you added any new dependencies.
5. Submit your pull request and someone will take a look!

### Style Guide

We don't expect you to read through a long style guide or be an expert in Go
before contributing. When necessary, a reviewer will be happy to help out with
any suggestions around code style when you submit your PR. Otherwise, the Devbox
codebase generally follows common Go idioms and patterns:

- If you're unfamiliar with idiomatic Go,
  [Effective Go](https://go.dev/doc/effective_go) and the
  [Google Go Style Guide](https://google.github.io/styleguide/go) are good
  resources.

### PR Titles and Commit Messages

PRs are squash-merged, so the PR title becomes the commit subject on `main`.
Please write PR titles in the
[Conventional Commits](https://www.conventionalcommits.org/) format:

    <type>(<optional scope>): <description>

For example, `feat(boxcli): add devbox skill command` or
`fix(shellgen): handle an empty store path`. The scope is optional; when you
use one, the name of the Go package you changed is a good choice.

This matters for releases. The weekly release picks the next version from the
commit subjects since the last release (see `scripts/release.ts`):

| Type                                                                | Example                                | Release bump            |
| ------------------------------------------------------------------- | -------------------------------------- | ----------------------- |
| `feat`                                                              | `feat(add): support --outputs`         | minor (0.23.1 → 0.24.0) |
| Any type with `!`, or `BREAKING CHANGE` in the body                 | `fix(config)!: drop the old format`    | minor (0.23.1 → 0.24.0) |
| `fix`, `perf`, `refactor`, `chore`, `ci`, `build`, `test`, `docs`   | `fix(nix): don't panic on empty path`  | patch (0.23.1 → 0.23.2) |

A new command, flag or user-facing behavior is a `feat`, even if the change is
small. Titles that aren't in this format (for example
`Add devbox skill command`) count as patch-level changes, so a release full of
new features can go out as a patch release. Use lowercase types: `Feat:` and
`feature:` aren't recognized. `docs:` commits, and changes that only touch
docs, examples or Markdown files, don't trigger a release on their own.

## Community Contribution License

Contributions made to this project must be made under the terms of the
[Apache 2 License](https://www.apache.org/licenses/LICENSE-2.0).

```
By making a contribution to this project, you certify that:

  a. The contribution was created in whole or in part by you and you have the right
  to submit it under the Apache 2 License; or

  b. The contribution is based upon previous work that, to the best of your
  knowledge, is covered under an appropriate open source license and you have the
  right under that license to submit that work with modifications, whether
  created in whole or in part by you, under the Apache 2 License; or

  c. The contribution was provided directly to you by some other person who
  certified (a), (b) or (c) and you have not modified it.

  d. You understand and agree that this project and the contribution are public
  and that a record of the contribution (including all personal information you
  submit with it, including your sign-off) is maintained indefinitely and may be
  redistributed consistent with this project or the open source license(s)
  involved.
```
