---
title: Commands
weight: 3
---

These pages show the gh extension. The Homebrew binary runs the same commands as `release-changes …`, and `--help`
and the hints in errors show whichever form fits the install.

```text
gh release-changes [-R [HOST/]OWNER/REPO]      default: the repository of the current directory
                   [--previous-tag <tag>]      default: GitHub's choice
                   [--since-final]             compare with the previous final release
                   [--link closing]            also the issues a pull request closes
                   [--debug]                   slog diagnostics on stderr
                   [--version]                 the bare version, then exit
│
├── items [<tag>]                              JSON contract
├── sort [<tag>]                               grouped "What's Changed" Markdown
├── describe [<tag>]                           the grouped list in the release's description
│     [--dry-run | --yes]
├── issues [<tag>]                             plain issue list per group
│     [--scope-issue-repo owner/repo]          default: the source repo
│     [--relative-to owner/repo]               default: the source repo
│     [--full-refs]
│     [--unlinked]                             also the pull requests without an issue
│     [--tasks]                                - [ ] #N instead of * #N
│     [--titles]                               * #N <title>, titles read from GitHub
├── dump [<tag>]                               issue details to write release notes from
│     [--scope-issue-repo owner/repo]
├── check-notes [<tag>] --file <path>          release notes against the issues of the release
│     [--scope-issue-repo owner/repo]          default: the source repo
│     [--relative-to owner/repo]               default: the source repo
├── ticket [<tag>]                             create or update the release ticket
│     [--create-in [host/]owner/repo]          default: the source repo
│     [--template <path>]                      default: .github/release-changes/ticket.md.tmpl
│     [--title <template>] [--label <name>]    default: the template's front matter
│     [--var key=value]                        .Vars in the template
│     [--dry-run | --yes]
│     [--require-markers]                      fail when the ticket has lost its markers
│     [--scope-issue-repo] [--relative-to] [--full-refs] [--unlinked] [--tasks] [--titles]
│   └── init [--dir <path>] [--force] [--stdout]
│                                              write a starter template
└── version [--dont-prettify]
```

## Global flags

| Flag                   | Default                        | Meaning                                                     |
|------------------------|--------------------------------|-------------------------------------------------------------|
| `-R`, `--repo`         | the current directory's remote | The source repository, as `OWNER/REPO` or `HOST/OWNER/REPO` |
| `--previous-tag <tag>` | GitHub's choice                | Compare with this tag instead                               |
| `--since-final`        | off                            | Compare with the newest final release older than the tag    |
| `--link closing`       | off                            | Also take the issues a pull request closes on GitHub        |
| `--debug`              | off                            | Write `slog` debug diagnostics to stderr                    |

A malformed `-R` fails before anything is fetched, with exit code `1` and an error along the lines of:

```text
error: invalid repository reference: want [HOST/]OWNER/REPO: -R "acme"
```

`--previous-tag` and `--since-final` exclude each other; passing both fails with exit code `1`.

`--version` is a root flag rather than a global one — it answers for the binary, so
`gh release-changes sort --version` is not a question `sort` has to have an opinion about. It is the same as
[`version --dont-prettify`](#version).

## The tag

Every command that works on a release takes its tag as an argument. Leave it out on a terminal and the tool
offers the repository's tags to pick from:

- newest first by semantic version (`v1.10.0` before `v1.9.0`, `v2.0.0` before `v2.0.0-rc.2`), release
  candidates and other pre-releases included;
- tags that are not a semantic version after them;
- 10 at a time — type to filter over all of them, arrows to move, Enter to pick, Ctrl+C to cancel; Esc ends or
  clears the filter.

The picker is drawn on stderr, and only shown when stdin and stdout are both terminals. Without them — output
redirected to a file or piped, a script, an agent's shell — a missing tag fails at once with exit code `1` and an
error along the lines of:

```text
error: operation requires an interactive terminal: pass the tag, as in `gh release-changes sort <tag>`,
or run it in a terminal to pick one
```

So `gh release-changes sort > notes.md` needs the tag, as do scripts and agents.

`--previous-tag` has no picker: GitHub's choice of base fits the release flow, and the flag takes a tag when you
want another one.

## The range

Any tag works as the target: final, release candidate or patch. The base is GitHub's choice, which fits a
release flow without logic of its own:

| Target        | Compared with |
|---------------|---------------|
| `v3.8.0`      | `v3.7.1`      |
| `v3.8.0-rc.1` | `v3.7.1`      |
| `v3.8.0-rc.3` | `v3.8.0-rc.2` |
| `v3.7.1`      | `v3.7.0`      |

A final is compared with the previous final, so it covers the whole release-candidate cycle. `--previous-tag`
overrides the base. Both tags must exist: `generate-notes` silently compares the default branch for an unknown
tag, so the tool checks them first and fails with `tag_not_found`. [The release flow]({{< ref "./release-flow.md" >}})
shows which range to use at which moment.

### The whole release cycle: `--since-final`

A later release candidate is compared with the one before it, so its list holds only what changed since. A
release ticket covers the whole release, though: it is created at `rc.1` and updated as candidates follow, and
should not shrink to the delta. `--since-final` compares with the newest final release — a semantic version
without a pre-release — older than the tag:

| Target        | GitHub's choice | `--since-final` |
|---------------|-----------------|-----------------|
| `v3.8.0-rc.1` | `v3.7.1`        | `v3.7.1`        |
| `v3.8.0-rc.3` | `v3.8.0-rc.2`   | `v3.7.1`        |
| `v3.8.0`      | `v3.7.1`        | `v3.7.1`        |
| `v3.7.1`      | `v3.7.0`        | `v3.7.0`        |

So every candidate of a release lists the same range its final will. The tags are read from the repository and
ordered by semantic version; tags that are not a semantic version are ignored. When there is no older final
release — the first release, or a tag that is no semantic version — the base is GitHub's choice after all, and
an `info:` line on stderr says so. `--since-final` excludes `--previous-tag`, and works for every command.

## Issue references in titles

Every command reads the issues of a pull request from its title, in the ways people write them:

| In the title                  | Read as                                                          |
|-------------------------------|------------------------------------------------------------------|
| `fix(12): …`, `fix(#12): …`   | An issue in the `--scope-issue-repo` repository, without a check |
| `#12` or `GH-12` elsewhere    | An issue of the source repository, when GitHub says it is one    |
| Zero: `000`, `#000`, `GH-000` | Nothing: a placeholder for "no issue"                            |

- `fix(12,#13): …` has two issue scopes; `fix: … (GH-12)`, `fix: … #12` and `#12: …` have a reference to check. A title
  outside the `<type>[(<scopes>)][!]: <subject>` format is read too, and stays under Unclassified.
- `GH-12` is read in any case, so `gh-12` too.
- The check is what tells an issue from a pull request, as `#12` can be either. A pull request, and a number that
  does not exist, is left out (`--debug` logs it). A pull request of the release itself needs no check. A mention
  counts: `fix: follow-up to #12` references `#12`.
- The checked issues follow the ones of the scopes, in title order. They reach every command: `items`, `sort` and
  `describe` (the order), `issues`, `dump`, `check-notes` and `ticket`.
- What GitHub would not link is no reference: a number glued to a word or a path (`v2#3`). `OWNER/REPO#12` and URLs
  are not read either.
- `#12` and `GH-12` are in the pull request's own repository. When `--scope-issue-repo` is another one they are left
  out, without a check (`--debug` logs them).
- It costs one GraphQL request per 100 references, and none for a release without any. It needs **Issues: read**, and
  **Pull requests: read** to recognise a pull request. A number the token may not read is left out with a warning on
  stderr, and the run exits `4` with its output printed; a request that fails as a whole fails the run.

Keys of other trackers (`ABC-123`) are not read.

## Closing references

A pull request can close more than its title says — `fix(12): …` with `Closes #12, closes #13` in its
description — and a `docs:` or `chore:` pull request often names no issue at all. `--link closing` also takes the
issues a pull request closes on GitHub: the ones a closing keyword (`Closes #13`, `Fixes #13`) or a link in the
pull request's Development sidebar connects to it.

```shell
gh release-changes --link closing issues v3.8.0
```

- They are added after the title's issues, so a pull request still sorts by the first issue of its title, and they
  reach every command: `items`, `sort` (the order), `issues`, `dump` and `check-notes`.
- Only issues in the repository the issue scopes point at count: `--scope-issue-repo` for the commands that
  have it, the source repository for the others. A number means nothing in another repository, so a reference
  there is left out (`--debug` logs it).
- `items` says where each issue came from in [`issue_sources`]({{< ref "./items-json.md#issue_sources" >}}).
- The group never changes: a `docs:` pull request that closes an issue lists it under Other, and an
  unclassified one under Unclassified. A pull request that closes an issue is no longer one
  [without an issue]({{< ref "#pull-requests-without-an-issue" >}}).
- It costs one GraphQL request per 100 pull requests. A pull request of the release that cannot be read fails
  the run.
- `closing` is the only source. Branch names (`8285-update-changelog`) are not read: on the releases this was
  measured on they added no issue, and gave false hits.

Without `--link` every output is exactly as before.

## Access

Authentication is `gh`'s own: `gh auth login`, `GH_TOKEN`, and `GH_HOST` or `-R HOST/OWNER/REPO` for GitHub
Enterprise. Generating release notes needs **Contents: write** on the repository, even though nothing is
created; with read access only, a run fails with `forbidden`. A repository that does not exist, or that the
token cannot see, fails with `repo_not_found`. [`ticket`](#ticket) also needs **Issues: write** on the repository
it writes the ticket to; its 403 says so, with the same `forbidden` kind. [`describe`](#describe) needs the workflow
permission too when the release's commit has other workflow files than the default branch. A release with
[references to check](#issue-references-in-titles) in its titles needs **Issues: read** and **Pull requests: read**.

## `version`

Prints the version to stdout, so it can be captured:

```shell
gh release-changes version                    # release-changes version 1.2.3
gh release-changes version --dont-prettify    # 1.2.3
gh release-changes --version                  # 1.2.3   — identical to --dont-prettify
```

## `items`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] items [<tag>]
```

Prints the changes of the release as one JSON object on stdout: the contract skills and automation build on.
The fields, the groups and the order are described in [The `items` JSON]({{< ref "./items-json.md" >}}).

Pull requests whose title is outside the `<type>[(<scopes>)][!]: <subject>` format land in the `unclassified`
group and are named in a warning on stderr; Dependabot's are in `dependencies` whatever their title. They do
not change the exit code.

## `sort`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] sort [<tag>]
```

Prints the grouped "What's Changed" list as Markdown on stdout, for developers and ops:

```markdown
## What's Changed

### Features

* **Breaking:** feat(12)!: drop the v1 API by @alice in https://github.com/owner/repo/pull/31
* feat(14): add an export by @bob in https://github.com/owner/repo/pull/30

### Bug fixes

* fix(13): keep the filter after a reload by @carol in https://github.com/owner/repo/pull/29
```

- One `###` heading per group that has items, in the order Features, Bug fixes, Other, Maintenance,
  Dependencies, Unclassified; empty groups are left out. A release without pull requests prints `No changes.`
- Lines keep GitHub's format, `* <title> by @<author> in <pr-url>`, so the links still render where the list is
  pasted. Within a group they are in the [items order]({{< ref "./items-json.md" >}}).
- A breaking change (a `!` before the colon) is prefixed with `**Breaking:**`; the title itself is unchanged.
- Unclassified items are named in a warning on stderr, as for `items`.

The output is stable — the same release always renders the same bytes — so it can be pasted into a release
description, or compared by a script, as is. [`describe`](#describe) puts it there for you.

## `describe`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] describe [<tag>] [--dry-run | --yes]
```

Puts the list of [`sort`](#sort) in the description of an existing GitHub release, followed by GitHub's own "New
Contributors" and "Full Changelog", and prints the release's URL:

```markdown
Your own introduction, which every run leaves alone.

<!-- gh-release-changes:start -->
## What's Changed

### Features

* feat(14): add an export by @bob in https://github.com/owner/repo/pull/30

## New Contributors

* @bob made their first contribution in https://github.com/owner/repo/pull/30

**Full Changelog**: https://github.com/owner/repo/compare/v1.0.0...v1.1.0
<!-- gh-release-changes:end -->
```

What somebody wrote in the description stays:

| The description has                              | A run                                                       |
|--------------------------------------------------|-------------------------------------------------------------|
| the markers                                      | replaces only what is between them                          |
| a list from GitHub or `sort` that nobody edited  | replaces that list, and keeps the text around it            |
| nothing                                          | adds the list                                               |
| other text, or a list with a line that is edited | keeps all of it, and adds the list below it, with a warning |

A line that somebody added to the list counts as an edit, and so does a list of your own below a `## What's Changed`
heading. A line that somebody took out does not: the list is replaced, and the line is back. To leave pull requests
out for good, exclude their label in `.github/release.yml`.

- On a terminal the new description is shown and confirmed first. `--yes` writes without asking, and `--dry-run`
  prints the complete new description on stdout and writes nothing. Without a terminal and without either, a run
  that would write fails with `interactive_required`. A description that is up to date is not written.
- Only the description changes: the title, the tag, and whether the release is a draft, a pre-release or the latest
  stay as they are. The release has to exist, as a draft or published; a tag without one fails with
  `release_not_found`. The tag of a draft does not have to exist yet: the list then goes up to the branch or commit the
  draft makes it from, so run it again when more is merged before you publish.
- A pull request that was renamed after the release was made counts as an edited line, as its old title is no longer
  in the notes GitHub generates.
- The range is GitHub's choice, as for `sort`: a later candidate holds what changed since the one before, and the
  final the whole release. `--since-final` gives every candidate the whole release.

### In a release workflow

Run it after the step that makes the release, and every release gets the grouped list:

```yaml
permissions:
  contents: write
  issues: read # tells the issues from the pull requests among the #N in titles
  pull-requests: read

steps:
  # … the step that creates the release, such as goreleaser
  - name: Group the changes in the release description
    env:
      GH_TOKEN: ${{ github.token }}
      TAG: ${{ github.ref_name }}
    run: |
      gh extension install specsnl/gh-release-changes --pin v0.5.0
      gh release-changes -R "$GITHUB_REPOSITORY" describe "$TAG" --yes
```

`describe` is in v0.5.0 and later.

- goreleaser writes a changelog of its own, a list of commits, unless `.goreleaser.yml` says otherwise. `describe`
  keeps that as text of yours and adds its list below it. Let goreleaser use GitHub's list, which is replaced:

  ```yaml
  changelog:
    use: github-native
  ```

- The token of the workflow cannot get the workflow permission, whatever `permissions` says. When the release's
  commit has other workflow files than the default branch, as on a release branch that changed them, the step fails
  with `forbidden`. Use a token of a GitHub App or a person that has the permission, or run `describe` yourself.

## `issues`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] issues [<tag>]
                   [--scope-issue-repo OWNER/REPO] [--relative-to OWNER/REPO] [--full-refs] [--unlinked]
                   [--tasks] [--titles]
```

Prints a plain issue list per group as Markdown on stdout, for the release ticket (PO, QA, acceptance):

```markdown
## Issues

### Features

* #14

### Bug fixes

* #12
* #13
```

The issues are the ones [the titles reference]({{< ref "#issue-references-in-titles" >}}): `fix(12,13): …` gives `#12`
and `#13`; with [`--link closing`]({{< ref "#closing-references" >}}) also the issues the pull requests close. Per
group they are listed ascending and deduplicated; groups without issues are left out, and a release without any
prints `No issues.` When that release does have pull requests, dependency updates aside, an `info:` line on stderr
says how many, and names `--link closing` and `--unlinked` as far as they are off (one line, wrapped here):

```text
info: no issue found for 3 pull requests; --link closing also finds the issues they close on GitHub,
--unlinked lists the pull requests themselves
```

| Flag                            | Default               | Meaning                                                                            |
|---------------------------------|-----------------------|------------------------------------------------------------------------------------|
| `--scope-issue-repo OWNER/REPO` | the source repository | The repository the issue scopes of the titles point at                             |
| `--relative-to OWNER/REPO`      | the source repository | The repository references are written relative to: the one the list is pasted into |
| `--full-refs`                   | off                   | Write every reference as `OWNER/REPO#N`                                            |
| `--unlinked`                    | off                   | Also list the pull requests without an issue                                       |
| `--tasks`                       | off                   | Write every line as a task: `- [ ] #N`                                             |
| `--titles`                      | off                   | Follow every issue reference with its title                                        |

A reference is short (`#N`) when the `--scope-issue-repo` repository equals the `--relative-to` repository,
compared without regard to case, and full (`OWNER/REPO#N`) otherwise, so it links to the right issue wherever
the list is pasted. Both flags take `OWNER/REPO` without a host; anything else fails before anything is fetched,
with exit code `1` and an error along the lines of:

```text
error: invalid repository reference: want [HOST/]OWNER/REPO: --scope-issue-repo "github.com/acme/web"
(an issue reference takes OWNER/REPO, without a host)
```

### Line formats

By default a line is a bullet with the bare reference, `* #12`: GitHub expands it with the issue's title and
state where the list is pasted. Two flags change the line for other places, and combine:

| Flags              | Line                | For                                                |
|--------------------|---------------------|----------------------------------------------------|
| —                  | `* #12`             | GitHub                                             |
| `--tasks`          | `- [ ] #12`         | A GitHub release ticket QA ticks issues off in     |
| `--titles`         | `* #12 <title>`     | Places that do not expand references: Zammad, mail |
| `--tasks --titles` | `- [ ] #12 <title>` | Both                                               |

- `--tasks` needs no extra request: GitHub renders a task-list reference with the issue's title and state too.
  With `--unlinked` the pull request lines become tasks as well.
- `--titles` reads the titles from the `--scope-issue-repo` repository, one GraphQL request per 25 issues, and
  only when an issue is referenced. The pull request lines of `--unlinked` already carry their title.
- An issue whose title cannot be read keeps its bare reference, is named in a warning on stderr, and the run
  exits `4`; the list is still printed.
- Grouping and ordering do not change.

### Pull requests without an issue

`--unlinked` adds a section after the issues, so nothing in the release stays invisible in the ticket:

```markdown
### Pull requests without an issue

* #1439 ci: update github actions and enable npm provenance
* #1543 feat: add a project metadata file
* #1565 Release v19.0.0
```

- It lists every pull request without an issue, by PR number, with its title as GitHub has it —
  features and fixes, but also Other, Maintenance and Unclassified changes.
- Dependency updates are left out: Dependabot bumps are noise in a ticket. There is no flag to bring them back;
  `sort` lists them.
- A pull request is in the source repository, so its reference is short when the `--relative-to` repository is
  the source repository and full otherwise — also when `--scope-issue-repo` points the issues elsewhere.
  `--full-refs` makes it full too.
- The section is left out when there is nothing to list, and without `--unlinked` the output is unchanged.
- Back-merges of a release branch (`chore: release/v3.8.0 >> main`) are Maintenance, so they are listed. Keep
  them out of the generated notes altogether with an `exclude` in the repository's `.github/release.yml`, which
  takes them out of every command's output, rather than out of this list alone.

## `notes` (hidden)

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] notes [<tag>]
```

A debugging aid, left out of `--help`: prints the body `generate-notes` returned for the tag, unparsed, to
stdout. With `--debug` the previous tag the comparison used is logged on stderr. It is not part of the
contract and may change or go away.

## `dump`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] dump [<tag>]
                   [--scope-issue-repo OWNER/REPO]
```

Prints everything needed to write release notes or a changelog for the release as one Markdown document on
stdout:

- **Every referenced issue** — the issues the titles reference (and with `--link closing` the issues the pull requests
  close), read from `--scope-issue-repo` (default: the source repository): title, state, labels, URL, description,
  comments, and the pull requests that close it (GitHub's `closedByPullRequestsReferences`, merged or not, each marked
  `In this release: yes` or `no`), with the release's own pull requests for it. A release pull request whose title
  references the issue while GitHub does not link it — "Related to #12" is no closing keyword — is described under
  **Unlinked pull requests in this release**, with its description.
- **Every feature or fix without an issue** — `feat` and `fix` titles without an issue: title, author, URL,
  and the pull request's description. A `fix(deps)` is a dependency update, not a fix, and is left out.
- **Breaking changes** are marked: `* **Breaking change**` on the issue or pull request, and `**Breaking:**` on
  the release's pull request line, as in `sort`.

```markdown
# Release v2.1.0

* Repository: example-org/app
* Compared with: v2.0.0
* Issues from: example-org/app

## Features

### Issue #12: Exports are too slow for large lists

* State: closed
* Labels: bug, export
* URL: https://github.com/example-org/app/issues/12
* **Breaking change**
* Pull requests in this release:
  * **Breaking:** feat(12)!: replace the export API by @alice in https://github.com/example-org/app/pull/40
  * fix(12,13): keep the filter after a reload by @carol in https://github.com/example-org/app/pull/42

#### Description

~~~markdown
…
~~~

#### Comments

##### @bob

~~~markdown
…
~~~

#### Linked pull requests

##### #40: feat(12)!: replace the export API

* State: merged
* Author: @alice
* URL: https://github.com/example-org/app/pull/40
* In this release: yes

~~~markdown
…
~~~

#### Unlinked pull requests in this release

##### #42: fix(12,13): keep the filter after a reload

* Author: @carol
* URL: https://github.com/example-org/app/pull/42

~~~markdown
…
~~~

### Pull request #44: feat: add a dark theme

* Author: @carol
* URL: https://github.com/example-org/app/pull/44

#### Description

~~~markdown
…
~~~
```

- One `##` heading per group, in the order of `sort`. An issue appears once, under the first group that
  references it; the features and fixes without an issue follow the issues of their group. Maintenance,
  dependency and unclassified changes without an issue are left out.
- Descriptions and comments are GitHub's Markdown, with line endings normalised, so the same release always
  renders the same bytes. Each is quoted in a `~~~markdown` fence, so its own headings cannot be read as the
  dump's; the fence is longer than any run of `~` in the text, so nothing inside can close it. Only the first
  100 comments of an issue are shown; the dump says how many it left out.
- An issue or pull request that cannot be read — it does not exist, the number is a pull request rather than an
  issue, the token may not see it — is noted in place with GitHub's reason (`_Could not be read: …_`) and named
  in a warning on stderr. The rest of the dump is still printed, and the run exits `4` rather than `0`.
- `--scope-issue-repo` takes `OWNER/REPO` without a host, as for `issues`; issues from another repository are
  written as `OWNER/REPO#N`. A malformed value fails
  before anything is fetched, with exit code `1` and the same error as for `issues`.

## `check-notes`

```shell
gh release-changes [-R OWNER/REPO] [--previous-tag <tag> | --since-final] check-notes [<tag>] --file <path>
                   [--scope-issue-repo OWNER/REPO] [--relative-to OWNER/REPO]
```

Checks release notes — written by hand or with a writing skill — against the release: every issue of the release
is referenced in them, and nothing outside it is. `--file -` reads the notes from stdin. The report is Markdown
on stdout:

```markdown
## Notes check

### Issues missing from the notes

* #1514

### References outside the release

* example-org/design-system#88
* #1600
```

Notes that cover the release print `The notes reference every issue of the release, and nothing outside it.`
and exit `0`; a section is left out when it is empty, and any difference exits `2`. That is the answer to the
question, not a failure: branch on it with `(( code & 2 ))`. A reference in a title that could not be checked adds `4`.

- **The issues of the release** are the ones the titles reference, as for `issues`, in the
  `--scope-issue-repo` repository (default: the source repository). With `--link closing` the issues the pull
  requests close are in the release too.
- **The references in the notes** are `#N`, `OWNER/REPO#N`, and issue and pull request URLs
  (`https://HOST/OWNER/REPO/issues/N`, `…/pull/N`). A bare `#N` is in the `--relative-to` repository (default:
  the source repository): set it to where the notes are published when that is not the source repository.
  Repositories are compared without regard to case.
- **A reference to one of the release's own pull requests** is in the release, so it is not reported — notes
  may name the pull request of a change without an issue. It does not cover the issue the pull request fixes.
- What GitHub would not link is not read as a reference either: `#N` glued to a word or a path (`v2#3`,
  `docs/guide/setup.md#12`), an HTML entity (`&#39;`), or a number followed by letters (`#12abc`). A path of two
  segments, `docs/setup.md#12`, reads as `OWNER/REPO#N`. References in code blocks are read like any
  other. Every number of a pair or range is read, as in `#12/#13` and `#12-#13`, but none in a URL to something else.
- The report writes its references relative to the `--relative-to` repository, as `issues` does.
- `--file` is required; a file that cannot be read fails the run with exit code `1` before the release is
  fetched. The repository flags take `OWNER/REPO` without a host and are checked first, with the same error as
  for `issues`.

## `ticket`

```shell
gh release-changes ticket [<tag>] [--create-in OWNER/REPO] [--var key=value]... [--dry-run | --yes]
gh release-changes ticket init
```

Creates the release ticket, an issue rendered from `.github/release-changes/ticket.md.tmpl`, and updates it for
every later release candidate: its title, and only the part of the body between its `gh-release-changes`
markers, are rewritten. It compares
with the previous final release by default, and lists the pull requests without an issue. `ticket init` writes
a starter template. The template's lookup order, data and functions are on
[The release ticket]({{< ref "./ticket.md" >}}).
