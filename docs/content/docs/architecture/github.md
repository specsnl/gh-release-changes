---
title: GitHub Client
weight: 5
---

`internal/github` is the only package that talks to GitHub. It goes through
[go-gh](https://github.com/cli/go-gh) end to end, so authentication, `GH_TOKEN`, `GH_HOST` and GitHub Enterprise
hosts are resolved the way `gh` resolves them, and the tool never sees a token.

| File            | Holds                                                                                |
|-----------------|--------------------------------------------------------------------------------------|
| `client.go`     | `Client`: repository resolution, the go-gh REST and GraphQL clients, error mapping   |
| `notes.go`      | `GenerateNotes`: the tag check, `generate-notes`, the previous tag from the response |
| `tags.go`       | `Tags`: every tag of the repository, for the tag picker, through GraphQL             |
| `issues.go`     | `Details`: issues and pull requests for `dump`; `IssueTitles` for `issues --titles`  |
| `candidates.go` | `CheckIssues`: which of the numbers in titles are issues                             |
| `closing.go`    | `ClosingIssues`: the issues each pull request closes, for `--link closing`           |
| `ticket.go`     | `TicketTemplates`, `Tickets`, `CreateTicket`, `UpdateTicket`: the release ticket     |
| `release.go`    | `Release`, `UpdateReleaseBody`: the release `describe` writes to                     |

## The repository

`-R` is parsed with go-gh's `repository.Parse`, so `OWNER/REPO` takes gh's default host and `HOST/OWNER/REPO`
an explicit one. Without `-R` the repository comes from the current directory's git remotes
(`repository.Current()`). The REST client is created for the repository's host, so a GitHub Enterprise `-R`
reaches that host's API.

## Generating the notes

`GenerateNotes(ctx, tag, previousTag)` makes up to three requests:

1. `GET /repos/{owner}/{repo}/git/ref/tags/{tag}` — the tag must exist. `generate-notes` does not fail on an
   unknown `tag_name`: it generates notes up to the default branch instead, so a typo would silently give the
   wrong range.
2. The same check for `previousTag`, when one is passed: `--previous-tag`, or the final release `--since-final`
   found.
3. `POST /repos/{owner}/{repo}/releases/generate-notes` with `tag_name`, and `previous_tag_name` only when
   given — otherwise GitHub chooses the base.
4. Instead of the `POST`, after a tag check that got a 404 or 409: `GET /repos/{owner}/{repo}`, to tell a
   missing repository from a missing tag, which are both a 404 on the ref lookup.

The changes are never read from the release body: it is editable, the generated notes are not.

`GenerateDraftNotes(ctx, tag, previousTag, target)` does the same for the tag of a draft release, without step 1. That
tag may not exist until the draft is published, so `target_commitish` is sent too: the branch or commit it will be made
from, which GitHub ignores when the tag exists.

The result is a `Notes{Body, PreviousTag}`. `PreviousTag` is the previous tag passed in when there is one, and otherwise
read from the `**Full Changelog**: …/compare/<previous>...<tag>` line GitHub ends the body with. A first release links
to `…/commits/<tag>` instead and has no previous tag (`""`).

## Tags

`Tags(ctx)` lists every tag through the repository's `refs(refPrefix: "refs/tags/")` connection, 100 per page,
following `endCursor` until `hasNextPage` is false. The tags come back in GitHub's order; `internal/semver` orders
them for the picker. A missing repository (`NOT_FOUND` on the `repository` field, or a `null` repository) is
`ErrRepoNotFound`; HTTP errors are mapped as below.

## Issue and pull request details

`Details(ctx, issueRepo, issues, pullRequests)` reads what `dump` describes in as few round trips as possible:
one GraphQL query per batch of 25 numbers, with one aliased field per number —

```graphql
query($issueOwner: String!, $issueName: String!, $prOwner: String!, $prName: String!) {
  issues: repository(owner: $issueOwner, name: $issueName) {
    i12: issue(number: 12) { ...issue }
  }
  pullRequests: repository(owner: $prOwner, name: $prName) {
    p44: pullRequest(number: 44) { ...pullRequest }
  }
}
```

— where an issue brings its labels, its first 100 comments and their total count, and the pull requests that
close it (`closedByPullRequestsReferences`, closed ones included). Issues come from `issueRepo`, pull requests
from the client's repository, both on the client's host. Only what a batch needs is declared: GraphQL rejects an
unused variable or fragment.

GitHub answers a number it cannot resolve with `null` under its alias and an error whose `path` names it
(`["issues", "i15"]`), and still answers the rest. Such a number lands in `UnreadableIssues` or
`UnreadablePullRequests` with GitHub's message; a missing issue repository makes every issue in it unreadable,
with the repository's message. Only a failure of the request as a whole is an error: an HTTP error (mapped as
below), or a GraphQL error without a path.

The result is a `changes.Details` of plain structs, so `internal/render` renders it without importing this
package.

`IssueTitles(ctx, issueRepo, issues)` is the same query with a titles-only selection, for `issues --titles`:
each alias spreads `...issueTitle` (`number title`) instead of `...issue`, so a batch of 25 brings no bodies,
labels, comments or pull requests, and the `pullRequest` fragment is left out with them. Batching, unreadable
numbers and errors work as for `Details`; the result is a `changes.IssueTitles` — the titles by number, and an
`Unreadable` map with GitHub's message.

## References in titles

`CheckIssues(ctx, numbers)` says which of the `#N` and `GH-N` references in the titles are issues of the client's
repository, with one query per 100 numbers:

```graphql
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    n57: issueOrPullRequest(number: 57) { __typename }
  }
}
```

An `Issue` lands in `Issues` of the `changes.IssueCheck`. A `PullRequest`, and a `null` whose error has the type
`NOT_FOUND`, is dropped and logged with `--debug`. Any other `null` — `FORBIDDEN`, for a token without Issues: read —
lands in `Unreadable` with GitHub's message; `graphQLReasons` passes the type on to tell the two apart. `NOT_FOUND` on
the repository itself is `ErrRepoNotFound`, so it does not pass for a release without issues.

## Closing references

`ClosingIssues(ctx, issueRepo, pullRequests)` reads, for `--link closing`, the issues each pull request of the
release closes on GitHub: its `closingIssuesReferences`, set by a closing keyword (`Closes #12`) or a link in
the Development sidebar. One query asks for 100 pull requests, each through an alias, so a release is usually
one round trip:

```graphql
query($owner: String!, $name: String!) {
  repository(owner: $owner, name: $name) {
    p40: pullRequest(number: 40) { ...closing }
  }
}
fragment closing on PullRequest {
  closingIssuesReferences(first: 25) { totalCount nodes { number repository { nameWithOwner } } }
}
```

The result is a plain `map[int][]int`, pull request to issue numbers, which `changes.LinkClosing` merges into
the items. A number only means something in one repository, so only references into `issueRepo` are kept,
compared without regard to case; the rest, and references beyond the first 25, are left out and logged with
`--debug`. The pull requests come from the release's own notes, so one that cannot be read fails the call with
GitHub's reason, rather than leaving its issues out unnoticed.

## The release ticket

`ticket` reads the template from the source repository and writes the issue to the `--create-in` one, each
through a `Client` of its own; see [Release Ticket]({{< ref "./ticket.md" >}}).

- `TicketTemplates(ctx, dir)`: `GET /repos/{owner}/{repo}/contents/{dir}` lists the directory on the default
  branch, and `GET …/contents/{path}` reads each `*.tmpl` file in it, base64-decoded. A 404 on the listing is
  no template, not an error.
- `Tickets(ctx, labels)`: `GET /repos/{owner}/{repo}/issues?labels=…&state=all&per_page=100`, page by page
  until a short one, without the pull requests the endpoint also returns.
- `CreateTicket` and `UpdateTicket`: `POST /repos/{owner}/{repo}/issues`, and `PATCH …/issues/{number}` with
  the title and body only.

## The release description

- `Release(ctx, tag)`: `GET /repos/{owner}/{repo}/releases/tags/{tag}`. That only finds published releases, so after
  a 404 a draft of the tag is looked for in `GET …/releases?per_page=100`, page by page until a short one. When there
  is no draft either, the tag check of `GenerateNotes` tells `ErrReleaseNotFound` from `ErrTagNotFound`.
- `UpdateReleaseBody(ctx, id, body)`: `PATCH …/releases/{id}` with only the `body`, so the title and the draft,
  pre-release and latest state stay as they are.

## Error mapping

| Response                                  | Error                                      |
|-------------------------------------------|--------------------------------------------|
| 404 or 409 (empty repository) on a tag    | `ErrTagNotFound`, or `ErrRepoNotFound`     |
| 404 on `generate-notes` or the repository | `ErrRepoNotFound`                          |
| 404 on writing a release                  | `ErrForbidden`: it was read just before    |
| 403                                       | `ErrForbidden`, with the permission needed |
| 403 with `X-RateLimit-Remaining: 0`       | go-gh's error, unmapped — not a permission |
| anything else (5xx, network)              | go-gh's error, unmapped                    |

Sentinels are wrapped with `%w` and the tag or repository they are about; the raw response is logged with
`--debug`. `mapErrorFor` takes the permission a 403 is reported as needing: Contents: write for the notes and
the other reads (`mapError`), Issues: read for the references in titles, Contents: write and the workflow permission
for writing a release, Issues: write for the ticket, Contents: read for its template and for reading a release. See
[Error Handling]({{< ref "./error-handling.md" >}}).

## The boundary for commands

Commands do not use `*github.Client` directly. `cmd.App` holds a `NewNotesSource` factory returning the
`NotesSource` interface — `GenerateNotes`, `GenerateDraftNotes`, and `Repo` for the resolved `OWNER/REPO` — and a `NewDetailsSource`
factory returning the `DetailsSource` interface (`Details`), a `NewTitleSource` factory returning the
`TitleSource` interface (`IssueTitles`), a `NewTagSource` factory returning the `TagSource` interface
(`Tags`), a `NewClosingSource` factory returning the `ClosingSource` interface (`ClosingIssues`), a
`NewTemplateSource` factory returning the `TemplateSource` interface (`TicketTemplates`), and a
`NewTicketTarget` factory returning the `TicketTarget` interface (`Tickets`, `CreateTicket`, `UpdateTicket`), so a
command test swaps in fakes and runs without HTTP. The client itself is
tested against a `net/http/httptest` server: `NewWithOptions` takes go-gh `ClientOptions`, and a test passes a
token and a `Transport` that redirects every request to the server. The GraphQL fakes answer from the query the
way GitHub does — the details fake from its aliases, failing a test on an unused variable or fragment, and the
tags fake page by page.
