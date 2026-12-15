<picture>
 <source media="(prefers-color-scheme: dark)" srcset="assets/devbox_logo_dark.svg">
 <source media="(prefers-color-scheme: light)" srcset="assets/devbox_logo_light.svg">
 <img alt="Devbox logo." src="assets/devbox_logo_light.svg">
</picture>

# Devbox

### Instant, easy, and predictable development environments

[![Join Discord](https://img.shields.io/discord/903306922852245526?color=7389D8&label=discord&logo=discord&logoColor=ffffff&cacheSeconds=1800)](https://discord.gg/agbskCJXk2)
![License: Apache 2.0](https://img.shields.io/github/license/jetify-com/devbox)
[![version](https://img.shields.io/github/v/release/jetify-com/devbox?color=green&label=version&sort=semver)](https://github.com/jetify-com/devbox/releases)
[![tests](https://github.com/jetify-com/devbox/actions/workflows/cli-post-release.yml/badge.svg)](https://github.com/jetify-com/devbox/actions/workflows/cli-release.yml?branch=main)
[![Built with Devbox](https://www.jetify.com/img/devbox/shield_galaxy.svg)](https://github.com/jetify-com/devbox/blob/main/CONTRIBUTING.md)

## What is it?

[Devbox](https://www.jetify.com/devbox/) is a command-line tool that lets you
easily create isolated shells for development. You start by defining the list of
packages required by your development environment, and devbox uses that
definition to create an isolated environment just for your application.

In practice, Devbox works similar to a package manager like `yarn` – except the
packages it manages are at the operating-system level (the sort of thing you
would normally install with `brew` or `apt-get`). With Devbox, you can install
over [400,000 package versions](https://www.nixhub.io) from the Nix Package
Registry

Devbox was originally developed by [Jetify](https://www.jetify.com) and is
internally powered by `nix`.

## Demo

The example below creates a development environment with `python 3.10` and
`go 1.18`, even though those packages are not installed in the underlying
machine. You can run commands in the environment with `devbox run`, or start an
interactive shell in it with `devbox shell`:

![screen cast](assets/devbox_demo.svg)

## Installing Devbox

Use the following install script to get the latest version of Devbox:

```sh
curl -fsSL https://raw.githubusercontent.com/jetify-com/devbox/main/install.sh | bash
```

The script ([install.sh](install.sh)) downloads the latest stable
[GitHub release](https://github.com/jetify-com/devbox/releases/latest), checks
its SHA-256 checksum, and installs it to `/usr/local/bin/devbox`. Pass `-f` to
skip the confirmation prompt. After that, devbox keeps itself up to date from
GitHub releases (`devbox version update`).

Read more on the
[Devbox docs](https://www.jetify.com/docs/devbox/installing-devbox/).

## Benefits

### A consistent shell for everyone on the team

Declare the list of tools needed by your project via a `devbox.json` file and
run `devbox shell`. Everyone working on the project gets a shell environment
with the exact same version of those tools.

### Try new tools without polluting your laptop

Development environments created by Devbox are isolated from everything else in
your laptop. Is there a tool you want to try without making a mess? Add it to a
Devbox shell, and remove it when you don't want it anymore – all while keeping
your laptop pristine.

### Don't sacrifice speed

Devbox can create isolated environments right on your laptop, without an
extra-layer of virtualization slowing your file system or every command. When
you're ready to ship, it'll turn it into an equivalent container – but not
before.

### Goodbye conflicting versions

Are you working on multiple projects, all of which need different versions of
the same binary? Instead of attempting to install conflicting versions of the
same binary on your laptop, create an isolated environment for each project, and
use whatever version you want for each.

### Take your environment with you

Devbox's dev environments are _portable_. We make it possible to declare your
environment exactly once, and use that single definition in several different
ways, including:

- A local shell created through `devbox shell`
- A devcontainer you can use with VSCode
- A Dockerfile so you can build a production image with the exact same tools you
  used for development.
- A remote development environment in the cloud that mirrors your local
  environment.

## Quickstart: Fast, Deterministic Shell

In this quickstart we'll create a development shell with specific tools
installed. These tools will only be available when using this Devbox shell,
ensuring we don't pollute your machine.

1. Open a terminal in a new empty folder.

2. Initialize Devbox:

   ```bash
   devbox init
   ```

   This creates a `devbox.json` file in the current directory. You should commit
   it to source control.

3. Add command-line tools from Nix. For example, to add Python 3.10:

   ```bash
   devbox add python@3.10
   ```

   Search for more packages on [Nixhub.io](https://www.nixhub.io)

4. Your `devbox.json` file keeps track of the packages you've added, it should
   now look like this:

   ```json
   {
     "packages": [
       "python@3.10"
     ]
   }
   ```

5. Start a new shell that has these tools installed:

   ```bash
   devbox shell
   ```

   You can tell you're in a Devbox shell (and not your regular terminal) because
   the shell prompt changed.

6. Use your favorite tools.

   In this example we installed Python 3.10, so let's use it.

   ```bash
   python --version
   ```

7. Your regular tools are also available including environment variables and
   config settings.

   ```bash
   git config --get user.name
   ```

8. To exit the Devbox shell and return to your regular shell:

   ```bash
   exit
   ```

Read more on the
[Devbox docs Quickstart](https://www.jetify.com/docs/devbox/quickstart/).

## Additional commands

`devbox help` - see all commands

See the
[CLI Reference](https://www.jetify.com/docs/devbox/cli-reference/devbox) for
the full list of commands.

## Join our Developer Community

- Chat with us by joining the [Devbox Discord Server](https://discord.gg/agbskCJXk2)
  – we have a #devbox channel dedicated to this project.
- File bug reports and feature requests using
  [Github Issues](https://github.com/jetify-com/devbox/issues)
- Follow us on [Jetify's Twitter](https://twitter.com/jetify_com) for product
  updates

## Contributing

Devbox is an opensource project, so contributions are always welcome. Please read
[our contributing guide](CONTRIBUTING.md) before submitting pull requests.

PR titles must follow [Conventional Commits](https://www.conventionalcommits.org/)
(for example `feat(boxcli): add skill command` or `fix(nix): handle empty store path`).
PRs are squash-merged, and the release version is picked from these titles: a
`feat` or a breaking change (`!`) makes a minor release, anything else a patch.
See [PR titles and commit messages](CONTRIBUTING.md#pr-titles-and-commit-messages).

[Devbox development readme](devbox.md)

[Package Search API](SEARCH_API.md)

## Related Work

Thanks to [Nix](https://nixos.org/) for providing isolated shells.

## License

This project is proudly open-source under the
[Apache 2.0 License](https://github.com/jetify-com/devbox/blob/main/LICENSE)
