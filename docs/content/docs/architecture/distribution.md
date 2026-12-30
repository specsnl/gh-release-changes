---
title: Distribution
weight: 7
---

goreleaser builds linux, darwin and windows × amd64 and arm64 on every `v*` tag, into two archive sets.

The `Release` workflow sets `GORELEASER_CURRENT_TAG` to the pushed tag. A final is usually tagged on the commit
of its last release candidate, and with two tags on one commit goreleaser would otherwise release the RC again.

## The gh extension

Raw binaries named `release-changes-<os>-<arch>[.exe]`. `gh extension install` takes the first asset whose name
**ends** in `<os>-<arch>` (plus `.exe` on Windows) and saves it under the repository name, `gh-release-changes`,
whatever the asset is called. That ending is the contract with gh; the `tar.gz` archives use underscores, so they
never match.

```sh
gh extension install specsnl/gh-release-changes
```

### Why a gh extension (unlike labelsync)

labelsync deliberately is not one: it manages its own token chain and runs in CI without gh. This tool is the
opposite case — read-mostly, used interactively and by agent skills on machines that already have gh — and
leaning on gh's authentication removes all token handling.

## Homebrew

`tar.gz` archives feed two casks in [`specsnl/homebrew-tap`](https://github.com/specsnl/homebrew-tap):
`release-changes@rc` on every tag, `release-changes` on stable tags only. The cask puts a standalone
`release-changes` on `PATH`, which gh does not treat as an extension, so Homebrew users run
`release-changes …`. The tap is written with the `HOMEBREW_TAP_GITHUB_TOKEN` organisation secret.

## The name

Only the repository has the `gh-` prefix, because gh requires it there; a standalone command does not need one.
`task build` does write `./gh-release-changes`: `gh extension install .` looks for a file named after the directory.

The output shows the command the user can type. `main` works it out once from the file name of the executable —
`gh release-changes` when it starts with `gh-`, as gh saves it, and `release-changes` otherwise — and passes it to
`cmd.NewApp`. `App.CommandName` then reaches Cobra as the root's `CommandDisplayNameAnnotation`, for the usage lines
and `cmd.CommandPath()`, and the handwritten help, the hints and the `ticket init` template directly. Text that names
the tool, such as the `version` line, uses `cmd.Name` and is the same for every install.

The `<!-- gh-release-changes:start -->` and `<!-- gh-release-changes:end -->` markers of the release ticket keep the
prefix: they are in existing tickets and templates, which could no longer be updated.

## Version injection

`internal/cmd.Version` is set with `-ldflags -X` by `.goreleaser.yml` and the Taskfile's `build`. A test asserts
both files name that exact path, because renaming the variable would make every build silently report `dev`.

`gh release-changes --version` is defined to mean `gh release-changes version --dont-prettify`, and both call
the same `writeVersion`, so the two cannot drift. The flag is local to the root, not persistent: it answers for
the binary, not for a subcommand. It is handled in the root's `RunE` rather than through Cobra's built-in
`cmd.Version`, which Cobra handles before `PersistentPreRunE` has pointed the `App` at the command's streams.
Without the flag the root's `RunE` prints the help, as a bare invocation did before.

## This site

Hugo with the [Hextra](https://github.com/imfing/hextra) theme under `docs/`, as a Hugo module in its own
`docs/go.mod` so the root `go mod tidy -diff` never sees it. The `Deploy Documentation` workflow builds it on
pushes to `main` that touch `docs/`, and deploys it to GitHub Pages at <https://gh-release-changes.specs.dev/>.
`docs/design.md` sits outside `docs/content/` and is not published.
