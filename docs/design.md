# Release Changes — Design Plan

> **Repo:** `specsnl/gh-release-changes` · **module:** `github.com/specsnl/gh-release-changes` · **binary:**
> `release-changes` · **docs:** <https://gh-release-changes.specs.dev/>
> Distributed as a `gh` CLI extension (`gh release-changes …`) and as a standalone binary through the Homebrew
> tap — see [Distribution](#distribution).

A Go CLI that reads GitHub's generated notes for a release and renders the same set of changes for each audience
that needs them: a grouped "What's Changed" list, an issue list for the release ticket, and an issue dump for an
LLM to write release notes from. It backs the `github-releases` plugin in `specsnl/agent-skills-public`.

Structure, conventions, and library choices deliberately mirror
[`specsnl/labelsync`](https://github.com/specsnl/labelsync), which in turn mirrors
[`specsnl/specs-cli`](https://github.com/specsnl/specs-cli). Where this design departs from labelsync, it says
so and why.

The design was first discussed in `specsnl/agent-skills-public` (`docs/plans/gh-github-releases.md` on the
`plan-gh-release-changes` branch); this document supersedes it.

---

## Goals

- One extraction step, renderers per audience: every output is derived from the same parsed items, so the
  grouped list, the issue list and the dump can never disagree.
- Deterministic where the work is mechanical (classify, sort, deduplicate); an LLM only for the prose, and only
  in the plugin, never in the CLI.
- Work for any tag: final, release candidate, or patch.
- No token handling of its own: authentication, `GH_TOKEN`, and GHES hosts all come from gh through `go-gh`.
- Scriptable: stable JSON for automation, stable Markdown for skills to print unchanged, meaningful exit codes,
  no prompts without a TTY.

## Non-goals

- Writing prose. The Dutch release notes and changelog are the plugin's job; the CLI hands it the facts.
- Managing releases. Creating and publishing one, and its title, tag and state, are up to GitHub, goreleaser or a
  person. Two things are written to GitHub: the release ticket (`ticket`), an issue, and the generated part of an
  existing release's description (`describe`, #61). The one thing written locally is `ticket init`'s starter
  template. Git state — branches, tags, dumps — is never changed.
- Supporting PR-title conventions other than the one the target repos enforce (see
  [Parser rules](#parser-rules)). No keyword fallback for free-form titles; the one source beyond the title is
  GitHub's own closing references, opt-in (`--link closing`).
- Reading issue numbers from branch names (`8285-update-changelog`). Measured on three woo releases (#28) it
  found no issue the titles and closing references did not, gave a doubtful hit, and matched only one of the
  branch styles in use.

---

## Source material

- specsnl/agent-skills-public#9 (`releases` branch): a plugin with `/releasenotes` and `/changelog` skills
  that write Dutch release notes and a changelog, backed by `scripts/get-release-issues.sh`. Reuse its writing
  instructions (`release-notes-instructions.md`, `changelog-instructions.md`) and the issue-dump behaviour of
  the script.
- specsnl/agent-skills-public#7: a personal `github-minvws-release-sorter` skill (Python, hardcoded PAT) that
  groups a release's "What's Changed" list and prints the issue numbers per group. Reuse its grouping and
  sorting rules.

Both are source material only and are not updated; specsnl/agent-skills-public#11 supersedes them.

## Problem

After tagging a release, the same set of changes is written up for several audiences:

| Artifact                      | Audience                 | Nature                                 |
|-------------------------------|--------------------------|----------------------------------------|
| Grouped "What's Changed"      | developers / ops         | Deterministic: classify and sort       |
| Issue list for release ticket | PO / QA / acceptance     | Deterministic: extract and deduplicate |
| Dutch changelog               | quick overview           | Judgement: summarise and filter (LLM)  |
| Dutch release notes           | end users / stakeholders | Judgement: translate user impact (LLM) |

All four come from one source.

## Facts about the current process

- A tag is created and GitHub's "auto generate release notes" fills the release body. That generated body
  is the base; versions for other target groups are derived from it.
- PR titles are enforced with `amannn/action-semantic-pull-request@v6`, with scopes `e2e` and `\d+`
  (issue number). Multiple scopes are comma-separated (`feat(6768,6747):`).
- Titles outside the format still get merged (`fixer-improvement` in `v3.8.0` of that repo), so the parser has
  to handle them.
- The release ticket is a GitHub issue, possibly in a different repo. It was created by hand;
  `ticket` (#1) creates and updates it from a template.
- Release notes are written for final tags, but it must also work for RC and patch/fix tags.

---

## Decisions

- **Source of truth:** the `generate-notes` API, never the (editable) release body:
  `POST /repos/{owner}/{repo}/releases/generate-notes` with `tag_name` and optional `previous_tag_name`. `describe`
  reads the body only to keep what somebody wrote in it.
- **Tooling:** a dedicated Go CLI in its own repo, built as a gh extension and released with goreleaser. The
  plugin ships no scripts of its own.
- **Plugin name:** `github-releases` (the `gh-` prefix belongs to the CLI repo, not the plugin).
- **Skill names (verb-object):**

  | Skill                  | Claude                  | Copilot                                 | Purpose                               |
  |------------------------|-------------------------|-----------------------------------------|---------------------------------------|
  | `write-release-notes`  | `/write-release-notes`  | `/github-releases:write-release-notes`  | Dutch release notes for end users     |
  | `write-changelog`      | `/write-changelog`      | `/github-releases:write-changelog`      | Dutch changelog                       |
  | `sort-release-changes` | `/sort-release-changes` | `/github-releases:sort-release-changes` | Grouped "What's Changed" + issue list |

- **Issue list format:** plain list per group. Issue scopes point at issues in the scope issue repo
  (`--scope-issue-repo`, default: the source repo). A reference is short (`#N`) when the scope issue repo equals
  the repo references are written relative to (`--relative-to`, default: the source repo) and full
  (`owner/repo#N`) otherwise; `--full-refs` forces the full form everywhere. Both flags take `OWNER/REPO` without
  a host — an issue reference has none — and the comparison ignores case, as GitHub does. They were
  `--issue-repo` and `--ticket-repo` up to v0.2, names that read as near-synonyms; the old names were
  deprecated aliases in v0.3 and are gone since v0.4. The list has an `## Issues` heading and a `###` heading per
  group, mirroring `sort`, with one `* <ref>` line per issue. `--unlinked` adds a trailing
  `### Pull requests without an issue` section, one `* #<pr> <title>` line per pull request by PR number: every
  group but Dependencies (`changes.Issueless`, which `dump`'s `changes.Untracked` narrows to features and
  fixes). Release back-merges are left to an `exclude` in `.github/release.yml`; `ticket` turns the section on.
  `--tasks` writes `- [ ] #N` (GitHub still expands it, and QA can tick it off) and `--titles` writes
  `* #N <title>` for places that do not expand references; they combine. The titles come from a titles-only
  selection of the details query, 25 issues per request; an unreadable title keeps the bare reference and the
  run exits `4`.
- **Range:** any tag (RC, patch or final) as target. The base is GitHub's choice, which already fits the
  release flow (verified on `minvws/nl-rdo-woo-web-private`): a final is compared with the previous final, so it
  covers the whole RC cycle (`v3.8.0` → `v3.7.1`); a first RC with the previous final (`v3.8.0-rc.1` →
  `v3.7.1`); a later RC with the previous RC (`v3.8.0-rc.3` → `v3.8.0-rc.2`); a patch with the release before it
  (`v3.7.1` → `v3.7.0`). The CLI adds no logic of its own by default; `--previous-tag` overrides the base.
- **`--since-final`:** a release ticket covers the whole release but is created at `rc.1` and updated as RCs
  follow, and for `rc.2` GitHub's base is `rc.1`. The persistent `--since-final` takes the newest final
  (non-pre-release) semver tag older than the target instead (`semver.PreviousFinal`): `v3.9.0-rc.2` → `v3.8.0`,
  the base GitHub picks for `v3.9.0-rc.1` and `v3.9.0`. It is a flag of its own rather than
  `--previous-tag final`, which would shadow a tag named `final`, and excludes `--previous-tag`. Without an older
  final tag GitHub chooses, with an info line on stderr. `ticket` uses it by default; `sort`, `issues` and
  `items` keep GitHub's choice unless it is passed.
- **References in titles:** up to v0.4 only digit scopes were issues, and a repository that writes `fix: … (GH-57)` or
  `#57: …` got `No issues.` without a word (#62). A fixed list of formats is read instead of a configurable pattern, so
  it works in every clone, workflow and skill without setup. A scope, `57` or `#57`, is an issue unchecked, as before.
  A `#57` or `GH-57` elsewhere can just as well be a pull request, so GitHub is asked (`issueOrPullRequest`, 100 per
  query, no request without a reference); a verified mention counts, as a mention and the issue a pull request resolves
  look the same. GitHub reads such a number in the pull request's own repository, so with another `--scope-issue-repo`
  they are left out. A number that is no issue is dropped silently; one the token may not read is warned about and the
  run exits `4`. Zero (`fix(000)`) is a placeholder. Keys of other trackers (`ABC-123`) are not read. When `issues` or
  `ticket` still finds no issue, an info line names the flags that are off and would show more.
- **`--link closing`:** a pull request can close more issues than its title names, and a `docs:` or `chore:`
  pull request often names none. The persistent `--link closing` adds the issues each pull request closes on
  GitHub (`closingIssuesReferences`: a closing keyword or a Development-sidebar link) to its `issues`, after the
  title's, and records both in `issue_sources`. Measured on three woo releases (#28, 152 pull requests) it added
  10 issues to the 58 of the titles, with no false hits. Only references into the scope issue repo count — a
  number is only meaningful in one repository — so the commands with `--scope-issue-repo` read them there, the
  others in the source repo. One aliased GraphQL query per 100 pull requests, 25 references each. Opt-in, so
  without it every output is unchanged; a branch-name source was measured and not built (see
  [Non-goals](#non-goals)).
- **The tag must exist:** `generate-notes` does not fail on an unknown `tag_name` — it silently compares the
  default branch instead (`v9.9.9-doesnotexist` returned a full body) — so the CLI checks the tag (and
  `--previous-tag`, when given) first and fails with `ErrTagNotFound`. The previous tag GitHub chose is read from
  the body's `**Full Changelog**: …/compare/<previous>...<tag>` link.
- **Breaking changes in `sort`:** the line is prefixed with `**Breaking:**` and the title is left as written, so
  the `!` stays and GitHub's line format (`* <title> by @<author> in <pr-url>`) is kept.
- **Unclassified items do not change the exit code.** They are shown in the Unclassified group and reported with
  a warning on stderr; enforcing the title format is the PR-title check's job, not the release tool's.
- **Tag picker:** without a tag argument on an interactive terminal, the CLI offers the tags in semver order
  (newest first, 10 visible) with type-to-filter over all of them. Without a terminal a missing tag is
  `ErrInteractiveRequired`; skills always pass the tag. Non-semver tags follow the semver ones. The picker is a
  `charm.land/huh/v2` `Select` drawn on stderr, behind a `TagPicker` seam on `App`. `--previous-tag` gets no
  picker: GitHub's base is right for the release flow, and a flag that sometimes prompts has no clean spelling
  for "pick one".
- **`ticket`:** creates or updates the release ticket from a Go `text/template`, by default
  `.github/release-changes/ticket.md.tmpl`, looked up as `--template`, the local checkout's root (not with `-R`;
  uncommitted edits count), the default branch through the contents API, then a built-in default. The root is
  `git rev-parse --show-toplevel`, else the nearest `.git` or `.jj` above, else `$GITHUB_WORKSPACE` in Actions.
  Every `*.tmpl` next to the entry point is a part (`{{ template }}`, or Helm's `include`). Functions are Sprout's
  without `env`, `filesystem`, `backward` and the deprecated `regexp`; data is `.Repo`, `.Tag`, `.Version`,
  `.PreviousTag`, `.Issues`, `.Items` and `.Vars` (`--var`, last wins), with `missingkey=error`. **Title and
  labels default from YAML front matter** in the entry point (not a sibling config: it travels with the template
  through every source), else `Release {{ .Version }}` and `release`. The ticket is found by every label plus
  the release version (`semver.Release`: `v1.4.0-rc.2` → `1.4.0`) as a whole version in the title, open or
  closed; more than one is `ErrTicketAmbiguous`. An update rewrites the title and the part between
  `<!-- gh-release-changes:start -->` and `<!-- gh-release-changes:end -->` (a template without them is wrapped
  whole) and leaves the labels; a ticket without them gets the part appended with a warning, or, under
  `--require-markers`, fails with `ErrTicketMarkersMissing`. `--since-final` and `--unlinked` are on by
  default; **`--link closing` is not**, as for every command — `--link` has no way to be turned off again. The
  ticket repo is `--create-in` (not `--ticket-repo`, which meant `--relative-to` up to v0.3), default the
  source repo, and `--relative-to` defaults to it. With stdin and stdout on a TTY the ticket is shown and
  confirmed; `--yes` skips that, `--dry-run` prints it, and neither without a TTY is `ErrInteractiveRequired` —
  unless the ticket is up to date, which needs no write. `ticket init` writes a starter set to
  `.github/release-changes/` in the root.
- **`describe`:** writes the output of `sort`, then GitHub's "New Contributors" and "Full Changelog", to the
  description of an existing release, between the markers `ticket` uses. Editing releases was a non-goal up to
  v0.4; it changed because every release otherwise keeps GitHub's flat list, or needs somebody to paste the grouped
  one. What somebody wrote is never replaced: without markers only a list nobody edited is, and any other
  description is kept whole, with the new part below it and a warning. That list is recognised line by line and not
  by comparing the whole text: GitHub leaves out "New Contributors" when it generates the notes of an older release
  again (4 of 26 releases measured differed, all only there). For the same reason that section is kept from the
  description when the notes no longer have it. A change that is not in the notes counts as edited, and so does
  anything added to the list; a line that was taken out does not, as a candidate's list is shorter too. The range is
  GitHub's choice, as for `sort`, so a candidate's description holds what changed since the one before.
  Confirmation, `--yes` and `--dry-run` are as for `ticket`.
- **`.github/release.yml`:** `generate-notes` reads it by default. PRs it excludes are considered not worth
  mentioning and stay out. Its categories only add `###` headings above the same `* … by @… in …` lines, and the
  parser ignores headings, so the CLI works with or without the file. The target repo has none today; a fixture
  with one is added when a repo that uses it comes along.

---

## CLI

```text
gh release-changes [-R owner/repo]              default: the repository of the current directory
                   [--previous-tag <tag>]       default: GitHub's choice
                   [--since-final]              compare with the previous final release
                   [--link closing]             also the issues a pull request closes
                   [--debug]                    slog diagnostics on stderr
                   [--version]                  same as: version --dont-prettify
│
├── items [<tag>]                               JSON contract, see below
├── sort [<tag>]                                grouped "What's Changed" Markdown
├── describe [<tag>] [--dry-run | --yes]        the grouped list in the release's description
├── issues [<tag>]                              plain issue list per group
│     [--scope-issue-repo owner/repo]           default: the source repo
│     [--relative-to owner/repo]                default: the source repo
│     [--full-refs]
│     [--unlinked]                              also the pull requests without an issue
│     [--tasks]                                 - [ ] #N instead of * #N
│     [--titles]                                * #N <title>, titles read from GitHub
├── dump [<tag>]                                issue details for the writing skills
│     [--scope-issue-repo owner/repo]
├── check-notes [<tag>] --file <path>           release notes against the issues of the release
│     [--scope-issue-repo owner/repo]           default: the source repo
│     [--relative-to owner/repo]                default: the source repo
├── ticket [<tag>]                              create/update the release issue
│     [--create-in [host/]owner/repo]           default: the source repo
│     [--template <path>] [--title <template>] [--label <name>] [--var key=value]
│     [--dry-run | --yes]
│   └── init [--dir <path>] [--force] [--stdout] write a starter template
└── version [--dont-prettify]
```

| Command       | Output                                                                        | Used by                                  |
|---------------|-------------------------------------------------------------------------------|------------------------------------------|
| `items`       | JSON: repo, tag, previous tag and the items                                   | skills, automation (contract)            |
| `sort`        | Grouped "What's Changed" Markdown                                             | `sort-release-changes`                   |
| `describe`    | Put the grouped list in the release's description; its URL on stdout          | automation                               |
| `issues`      | Plain issue list per group                                                    | `sort-release-changes`                   |
| `dump`        | Issue details, comments and linked PRs for the LLM                            | `write-release-notes`, `write-changelog` |
| `check-notes` | The issues missing from release notes, and the references outside the release | skills, automation                       |
| `ticket`      | Create/update the release issue in the ticket repo; its URL on stdout         | automation                               |

The product of every command goes to stdout; everything else — progress, warnings, errors — goes to stderr, so
`gh release-changes sort v1.2.0 > notes.md` captures only the notes.

### `items` JSON

An object, so fields can be added without breaking consumers. Field names and group identifiers are public API:
they may be added to, never renamed.

```json
{
  "repo": "owner/repo",
  "tag": "v3.7.0",
  "previous_tag": "v3.6.2",
  "items": [
    {
      "pr": 123,
      "title": "feat(6768,6747)!: …",
      "type": "feat",
      "scopes": ["6768", "6747"],
      "breaking": true,
      "issues": [6768, 6747],
      "author": "octocat",
      "bot": false,
      "url": "https://github.com/owner/repo/pull/123",
      "group": "features"
    }
  ]
}
```

Group identifiers: `features`, `fixes`, `other`, `maintenance`, `dependencies`, `unclassified`.

With `--link closing` every item also has `"issue_sources": {"title": [6768, 6747], "closing": [6747, 7001]}`,
and `issues` is their union: the title's numbers in title order, then the closing ones not among them,
ascending. Without `--link` the field is left out.

### Parser rules

Strict, matching the PR-title action:

- Line format: `* <title> by @<author> in <pr-url>`; ignore headings, "New Contributors" and the
  "Full Changelog" line. Authors include bots (`@dependabot[bot]` → author `dependabot[bot]`, `bot: true`);
  the PR URL may be on any host (GHES).
- Title format: `<type>[(<scopes>)][!]: <subject>`. `!` marks a breaking change (`breaking: true`). One space
  after the colon is required and more are allowed, as the action's `: (.*)` header pattern allows them.
- Types: the action defaults (`feat fix docs style refactor perf test build ci chore revert`).
- Groups and order: Features (`feat`), Bug fixes (`fix`), Other (`docs test ci refactor perf style build`,
  `revert`), Maintenance (`chore`), Dependencies (`deps`/`deps-dev` scope or dependabot author),
  Unclassified (titles that do not match the format, e.g. GitHub's `Revert "…"`; always shown, never dropped).
- Dependencies takes precedence over the type: `fix(deps): …` and `chore(deps): …` both land in Dependencies,
  not in Bug fixes or Maintenance. A dependabot PR is a dependency even when its title is outside the format.
- Issue numbers: issue scopes (`\d+` or `#\d+`; `e2e` and other scopes ignored), comma-separated, zero ignored.
  No `+`/`&`/`and` separators and no keyword fallback for titles without a type.
- Candidates: every other `#N` or `GH-N` in a title, in the format or not, unless it is zero, glued to what precedes
  it (`v2#3`, `OWNER/REPO#57`), in a URL, or a pull request of the release itself. The ones GitHub says are issues are
  added after parsing, after the scopes and in title order. `--link closing` then adds the issues a pull request
  closes. An unclassified item can get issues both ways, and stays Unclassified.
- Sorting: by first issue number, then PR number (no issue → bottom); Dependencies by PR number.
  Issue list: per group ascending, deduplicated.

### `dump`

Every referenced issue (title, body, labels, state, comments and `closedByPullRequestsReferences`), plus
`feat`/`fix` PRs without an issue, in one Markdown document, per group, with breaking changes marked. What was
written on GitHub is quoted in a `~~~markdown` fence, so its headings never mix with the dump's own. A release
PR whose title references an issue that does not link it is described under that issue too, and each linked PR
says whether it is in the release. Fetched
through GraphQL, one aliased field per number and 25 numbers per query, so a release is one or two round trips.
An issue that cannot be read is noted in the output and reported on stderr; it does not abort the dump, and
the run exits `4`.

### `check-notes`

Release notes against the release, mechanically, so a writing skill can check its own output: the issues of the
release (`changes.ReferencedIssues`, in `--scope-issue-repo`) the notes do not reference, and the references in
the notes (`#N` in `--relative-to`, `OWNER/REPO#N`, issue and pull request URLs) to neither an issue nor a pull
request of the release. Extraction and comparison are pure, in `internal/changes/notes.go`. A difference is an
outcome, `2`, not an error.

### Exit codes

Borrowed from labelsync, which borrowed them from `terraform plan -detailed-exitcode`. The outcome codes are
disjoint bits and combine; `1` stays exclusive.

| Code | Meaning                                                                           |
|------|-----------------------------------------------------------------------------------|
| `0`  | Success                                                                           |
| `1`  | Error (unknown tag, auth failure, unrecoverable API error, interactive guard)     |
| `2`  | Rendered, and it reports a mismatch — `check-notes` found a difference            |
| `4`  | Rendered, but something was skipped — an issue `dump` could not read, for example |

Unclassified items are not an outcome: they are rendered and warned about, and the run still exits `0` — see
[Decisions](#decisions).

The bits are those of labelsync: `2` is its drift, which `check-notes` uses for notes that disagree with the
release. `internal/util/exit` holds the codes; a command returns an error and never calls `os.Exit`. An outcome
that is not a failure travels on an `*exit.Err` with a nil `Err` field, and `main` maps the error to a code with
`exit.Of` and prints it — or nothing, for a silent carrier — through `output.Writer`.

### Non-interactive guard

A prompt is only ever shown when stdin and stdout are terminals. Without one, a missing tag fails immediately
with `ErrInteractiveRequired` rather than hanging a pipeline or an agent's shell.

---

## Package structure

Mirrors labelsync.

```text
gh-release-changes/
├── main.go                       # cmd.Execute(), exit.Of
├── go.mod
└── internal/
    ├── releasechanges/           # ≈ labelsync's internal/labelsync
    │   └── errors.go             # sentinel errors + KindOf()
    ├── cmd/                      # one file per Cobra command
    │   ├── root.go
    │   ├── app.go                # App struct, persistent flags
    │   ├── tag.go                # the tag argument, the interactive guard, the picker
    │   ├── items.go
    │   ├── sort.go
    │   ├── issues.go
    │   ├── describe.go           # the grouped list in the release's description
    │   ├── dump.go
    │   ├── checknotes.go         # release notes against the issues of the release
    │   ├── ticket.go             # the release ticket: template lookup, find, create, update
    │   ├── ticketinit.go         # ticket init: the starter template
    │   ├── notes.go              # hidden: the raw generated body, for debugging
    │   └── version.go
    ├── github/                   # the only package that talks to GitHub, through go-gh
    │   ├── client.go             # REST + GraphQL clients from go-gh, error mapping to sentinels
    │   ├── notes.go              # tag existence check, generate-notes
    │   ├── tags.go               # tag listing for the picker
    │   ├── issues.go             # issue / PR details for dump
    │   ├── candidates.go         # which numbers in titles are issues
    │   ├── closing.go            # the issues each pull request closes, for --link closing
    │   ├── release.go            # find a release, published or draft, and write its description
    │   └── ticket.go             # ticket templates (contents API), find/create/update the ticket issue
    ├── checkout/                 # the local checkout: repository root, templates on disk
    ├── changes/                  # pure, no network
    │   ├── item.go               # Item, Group, Release — the items JSON contract
    │   ├── parse.go              # generated-notes body → []Item (the parser rules)
    │   ├── sort.go               # grouping, ordering, issue deduplication
    │   ├── link.go               # the checked references and the closing issues merged into the items
    │   ├── trailer.go            # GitHub's list and trailer in a release description
    │   └── notes.go              # references in release notes, compared with the release
    ├── render/                   # pure: Release → sort Markdown, issue list, dump Markdown, ticket template
    ├── semver/                   # pure: tag ordering, a release's version (Masterminds/semver)
    └── util/
        ├── exit/                 # exit codes
        └── output/               # Writer for stderr diagnostics, slog setup, TTY detection
```

### Why `changes`, `render` and `semver` are isolated

None of them imports `internal/github`. They take plain structs (or a string body) and return plain structs or
text. Two consequences, the same as in labelsync:

1. Everything interesting — the parser rules, grouping, ordering, reference formatting, semver ordering — is
   testable with table-driven stdlib tests and golden files, with zero HTTP mocking.
2. A future "render from a saved `items` file" mode is a thin deserialisation shell rather than a refactor.

### Departures from labelsync

- **No own auth chain or HTTP client.** labelsync resolves a token itself and talks to GitHub through
  go-github; it only borrows `go-gh/pkg/auth`. This tool is a gh extension, so it uses go-gh's `api` clients
  end to end and never sees a token.
- **No `--output pretty|json`.** labelsync reports on a run; here the product *is* the output (Markdown or
  JSON by command), so there is no second rendering of it. Diagnostics still go through `output.Writer`.
- **No config file, XDG paths, cache, or rate limiter.** A run is a handful of requests.
- **A plain-text `output.Writer`.** One concrete type, no interface, no colour and no NDJSON mode: it writes
  `info: …`, `warning: …` and `error: …` lines on stderr. labelsync styles its diagnostics with lipgloss because
  it reports on a run; here the few lines around the product do not earn the dependency.

---

## Error handling

Sentinel errors live in `internal/releasechanges/errors.go` and are always wrapped with `%w`, exactly the
labelsync pattern:

```go
return fmt.Errorf("%w: %s", releasechanges.ErrTagNotFound, tag)
```

```go
func KindOf(err error) string // stable kind string, or "" when no known sentinel is wrapped
```

The kind strings are a public contract, for a future machine-readable error output and for skills that match
on them. They may be added to, never renamed. `main` prints the error once, as `error: <message>` on stderr;
Cobra's own error print and the usage block on runtime failures are silenced.

| Sentinel                  | Kind string              |
|---------------------------|--------------------------|
| `ErrRepoNotFound`         | `repo_not_found`         |
| `ErrTagNotFound`          | `tag_not_found`          |
| `ErrReleaseNotFound`      | `release_not_found`      |
| `ErrForbidden`            | `forbidden`              |
| `ErrInteractiveRequired`  | `interactive_required`   |
| `ErrInvalidRepoRef`       | `invalid_repo_ref`       |
| `ErrTemplate`             | `template`               |
| `ErrTemplateExists`       | `template_exists`        |
| `ErrNoRepoRoot`           | `no_repo_root`           |
| `ErrTicketAmbiguous`      | `ticket_ambiguous`       |
| `ErrTicketMarkersMissing` | `ticket_markers_missing` |

**Adding a sentinel means adding a row here, a `KindOf` case, and an entry in the `allSentinels` test table**,
which parses the package source for exported `Err*` variables so an untabled sentinel fails the build.

## Output

The command's product is written to stdout as-is, through `App.Stdout`. All other user-facing output goes
through `output.Writer` (`Info`, `Warn`, `Error`, `WriteErr`) on stderr. `log/slog` is a **debug-only diagnostic
channel on stderr**, silent unless `--debug`, and never used for reporting.

`cmd.App` holds both streams, the slog level, and the resolved persistent flags (`-R`, `--previous-tag`,
`--since-final`, `--link`, `--debug`). Every command is built with it, and the root's `PersistentPreRunE` rebuilds the
streams over `cmd.OutOrStdout()` / `cmd.ErrOrStderr()`, so a test drives the whole tree with buffers. `-R` is checked
for `[HOST/]OWNER/REPO` shape there (`ErrInvalidRepoRef`); whether the repository exists is GitHub's answer.

`output.IsTTY` answers the non-interactive guard with the isatty ioctl (`golang.org/x/term`), not the file mode:
`/dev/null` is a character device too.

---

## Authentication

gh's own: `gh auth login`, `GH_TOKEN`, and `GH_HOST` for GitHub Enterprise, all resolved by go-gh. The tool
never reads, stores, or prints a token.

`generate-notes` needs repository **Contents: write** (GitHub's fine-grained permissions table), even though it
creates nothing. Users with read-only access cannot use the tool on a repo, and a future CI token needs
`contents: write`. The 403 error (`ErrForbidden`) says so rather than only that the call was forbidden.

`describe` edits the release with the same **Contents: write**. GitHub also wants the workflow permission when the
release's commit has other workflow files than the default branch, and answers with a 404 without it, which is
reported as `ErrForbidden` too. The `GITHUB_TOKEN` of Actions cannot get that permission.

Checking the references in titles needs **Issues: read**, and **Pull requests: read** to recognise a pull request.
Without them the run does not fail: the references are left out with a warning, and it exits `4`.

`ticket` also needs **Issues: write** on the repository it writes the ticket to. `ErrForbidden`'s own message is
just `forbidden`: each call site adds the permission it needs, so the kind stays `forbidden` for both.

---

## Testing strategy

Stdlib `testing` only, as in labelsync.

| Package   | Approach                                                                                                        |
|-----------|-----------------------------------------------------------------------------------------------------------------|
| `changes` | **The core suite.** Table-driven over every parser rule; golden `items` output over captured bodies             |
| `render`  | Golden files for `sort`, `issues` (short, full, `--full-refs`, `--unlinked`, `--tasks`, `--titles`), and `dump` |
| `semver`  | Table-driven ordering, pre-releases, non-semver tags                                                            |
| `github`  | `net/http/httptest` fake: tag check, generate-notes, 403/404 mapping to sentinels, pagination, closing refs     |
| `cmd`     | End to end against a fake `github` boundary: stdout/stderr split, exit codes, interactive guard                 |

The captured `generate-notes` bodies in `internal/changes/testdata/` cover a final release, an RC, a patch
release, dependabot PRs, and a repo with a `.github/release.yml`. They are anonymised — repositories, people and
identifying titles — because the fixtures are published with the code.

Determinism deserves an explicit test: the same body parsed and rendered twice gives byte-identical output.

## Dependencies

| Package                            | Purpose                                     | Shared with labelsync             |
|------------------------------------|---------------------------------------------|-----------------------------------|
| `github.com/spf13/cobra`           | Command tree                                | yes                               |
| `github.com/cli/go-gh/v2`          | Repo resolution, REST/GraphQL clients, auth | yes (auth only there)             |
| `charm.land/huh/v2`                | The tag picker (filterable select)          | yes                               |
| `golang.org/x/term`                | TTY detection for the non-interactive guard | no (`charmbracelet/x/term` there) |
| `github.com/go-sprout/sprout`      | The ticket template's functions (#1)        | no                                |
| `github.com/Masterminds/semver/v3` | Version parsing and precedence              | no (specs-cli uses it)            |
| `go.yaml.in/yaml/v3`               | The ticket template's front matter          | no                                |

Anything beyond these is proposed in the issue that needs it.

---

## Distribution

goreleaser, linux/darwin/windows × amd64/arm64, two archive sets:

- `gh-extension` — raw binaries named `release-changes-<os>-<arch>[.exe]`. `gh extension install` only matches the
  end of the name, `<os>-<arch>[.exe]`, and saves the binary under the repository name. **That ending is a contract
  with gh; do not change it.**
- `homebrew` — `tar.gz` archives feeding two casks in `specsnl/homebrew-tap/Casks`: `release-changes@rc` on
  every tag, `release-changes` on stable tags only (`skip_upload: auto`), same pattern as labelsync.

### Why a `gh` extension (unlike labelsync)

labelsync deliberately is not one: it manages its own token chain and runs in CI without gh. This tool is
the opposite case — it is read-mostly, used interactively and by agent skills on machines that already have
gh, and leaning on gh's auth removes all token handling. The Homebrew cask stays as a second channel; it puts a
standalone `release-changes` on `PATH`, which gh does not treat as an extension, so brew users run
`release-changes …` and the skills accept either form.

Only the repository keeps the `gh-` prefix, which gh requires there. Help, examples and hints show the command that
fits the install, worked out from the executable's file name; the ticket markers keep the prefix, because existing
tickets have them.

## Documentation site

A Hugo site on the Hextra theme under `docs/`, published to GitHub Pages at
<https://gh-release-changes.specs.dev/>, set up the same way as labelsync's: `docs/content/` is published
(usage and architecture pages), `docs/design.md` sits outside it and is not. Hextra (v0.13) is a Hugo module in its
own `docs/go.mod`; Hugo is pinned to the newest `hugomods/hugo` non-root image (0.165.0, behind Hugo's own latest)
in `compose.yml`, and the `Deploy Documentation` workflow uses the same version. Unlike labelsync's, the site
carries a single override, `layouts/_partials/custom/head-end.html`, for the specs.nl brand colour: the footer
line comes from `params.footer` plus `i18n/en.yaml`, and labelsync's layout CSS and `card.html` fix are not
needed on Hextra v0.13. The DNS record is managed in OpenTofu (specsnl/specsops-opentofu#82).

## Repository scaffolding

Done in the scaffold (2026-11-01): repo (public, topic `gh-extension`), Go module and cobra root with
`version`, Taskfile + Docker Compose, golangci-lint (`wsl_v5`, `whitespace`, `modernize`), markdownlint,
Dependabot, goreleaser, the `HOMEBREW_TAP_GITHUB_TOKEN` org secret, and rulesets (`main` only through a PR with
`Unit tests` and `Markdown gate` green; tags must start with `v`). `task checkall` and `task release:dry-run`
pass.

Learned along the way:

- golangci-lint refuses a `go` directive newer than the Go it is built with, so do not bump `go.mod` past what
  golangci-lint supports. `go.mod` says `go 1.27.5` since golangci-lint v2.16, which is built with Go 1.27.
- GoReleaser v2.19 deprecated `homebrew_casks.hooks.*.install`; CI runs `goreleaser check`, which fails on
  deprecations. The cask hook uses `install_steps` (`on_macos` / `run` / `{{ .StagedPath }}`). Keep the
  `goreleaser` image in `compose.yml` on the same version CI resolves (`~> v2`), currently v2.20.7. The same
  deprecation was filed for the siblings: specsnl/labelsync#133, specsnl/specs-cli#166, specsnl/specsdeployd#7.
- The goreleaser container needs `HOME: /tmp`, otherwise git cannot write its `safe.directory` entry.
- Dependabot's `go_modules` run failed once with a 404 on GitHub's updater image: transient, not config.

---

## Milestones

Tracked as GitHub milestones; GitHub's native "blocked by" links give the order inside them.

| Milestone | Scope                                                                                      |
|-----------|--------------------------------------------------------------------------------------------|
| `v0.1`    | Foundation, fetch, parser, `items`, `sort`, `issues`, the docs site, release `v0.1.0-rc.1` |
| `v0.2`    | `dump` and the interactive tag picker                                                      |
| `v0.3`    | `issues` improvements: `--since-final`, `issues` formats, notes check, `--link closing`    |
| `v0.4`    | `ticket`, the release-flow page, removing the renamed flags' aliases                       |

The `github-releases` plugin follows `dump`, in `specsnl/agent-skills-public` (specsnl/agent-skills-public#11).

### Build order

The critical path is **foundation → fetch + parser → `items` → `sort` / `issues` → release `v0.1.0-rc.1`**.
The parser, the foundation and the docs site need nothing and can start at once. The `generate-notes` spike (#7)
is answered in [Decisions](#decisions) and [Authentication](#authentication).

---

## Plugin design (`specsnl/agent-skills-public`)

Built in that repo, tracked in specsnl/agent-skills-public#11. A new plugin `plugins/github-releases`:

- `plugin.json`, `.claude-plugin/marketplace.json` entry and root `README.md` table row, all with the same
  description covering both sorting and writing.
- `skills/write-release-notes/` and `skills/write-changelog/`: run `gh release-changes dump <tag>`, then
  write the Dutch text following their instruction files (based on the specsnl/agent-skills-public#9
  instructions, cleaned up).
- `skills/sort-release-changes/`: run `gh release-changes sort` and `issues`, and show both blocks
  unchanged in separate code fences.
- Every skill checks that the CLI is available, as `gh release-changes` (gh extension) or `release-changes`
  (Homebrew; `gh-release-changes` up to v0.4.0), and prints install instructions if neither is.
- `README.md`: Claude and Copilot install commands and invocations for every skill; requirements `gh` +
  `gh extension install specsnl/gh-release-changes`.
