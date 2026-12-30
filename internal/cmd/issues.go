package cmd

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/releasechanges"
	"github.com/specsnl/gh-release-changes/internal/render"
	"github.com/specsnl/gh-release-changes/internal/util/exit"
)

// The repository flags of the commands that read issue references: issues,
// dump and check-notes.
const (
	flagScopeIssueRepo = "scope-issue-repo"
	flagRelativeTo     = "relative-to"
)

// newIssuesCmd prints the plain issue list per group, for the release ticket.
//
// With --titles an issue whose title cannot be read keeps its bare reference,
// is warned about on stderr, and the run exits 4 (skipped): the list is still
// worth pasting.
func newIssuesCmd(app *App) *cobra.Command {
	var (
		scopeIssueRepo, relativeTo string
		fullRefs                   bool
		list                       render.IssueList
		titles                     bool
	)

	cmd := &cobra.Command{
		Use:   "issues [<tag>]",
		Short: "Print the issues of a release per group, for the release ticket",
		Args:  tagArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkIssueRepoFlags(scopeIssueRepo, relativeTo); err != nil {
				return err
			}

			tag, err := app.resolveTag(cmd, args)
			if err != nil {
				return err
			}

			release, err := app.loadRelease(cmd.Context(), tag, scopeIssueRepo)
			if err != nil {
				return err
			}

			refs := issueRefs(release.Release, scopeIssueRepo, relativeTo)
			refs.Full = fullRefs

			app.hintNoIssues(release.Items, list.Unlinked)

			var unreadable map[int]string

			if titles {
				list.Titles, unreadable, err = app.issueTitles(cmd.Context(), release.Release, refs)
				if err != nil {
					return err
				}
			}

			if _, err := io.WriteString(app.Stdout, render.Issues(release.Items, refs, list)); err != nil {
				return err
			}

			return outcome(release.skipped | app.warnUnreadableTitles(refs, unreadable))
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&scopeIssueRepo, flagScopeIssueRepo, "",
		"The OWNER/REPO the issue scopes of the titles point at (default: the source repository)")
	flags.StringVar(&relativeTo, flagRelativeTo, "",
		"Write references relative to this OWNER/REPO: #N for its own issues (default: the source repository)")
	flags.BoolVar(&fullRefs, "full-refs", false, "Write every reference as OWNER/REPO#N")
	flags.BoolVar(&list.Unlinked, "unlinked", false, "Also list the pull requests without an issue, dependency updates aside")
	flags.BoolVar(&list.Tasks, "tasks", false, "Write every line as a task: - [ ] #N")
	flags.BoolVar(&titles, "titles", false, "Follow every issue reference with the issue's title, read from GitHub")

	return cmd
}

// issueTitles reads the titles of the issues release references, for --titles.
// What cannot be read is returned in unreadable, with GitHub's reason.
func (a *App) issueTitles(ctx context.Context, release changes.Release, refs render.IssueRefs) (titles, unreadable map[int]string, err error) {
	issues := changes.ReferencedIssues(release.Items)
	if len(issues) == 0 {
		return nil, nil, nil
	}

	source, err := a.NewTitleSource(a.Repo)
	if err != nil {
		return nil, nil, err
	}

	fetched, err := source.IssueTitles(ctx, refs.IssueRepo, issues)
	if err != nil {
		return nil, nil, err
	}

	return fetched.Titles, fetched.Unreadable, nil
}

// warnUnreadableTitles warns about every title --titles could not read, and
// returns the skipped outcome when there is one: the list is still worth
// pasting.
func (a *App) warnUnreadableTitles(refs render.IssueRefs, unreadable map[int]string) exit.Code {
	for _, n := range sortedKeys(unreadable) {
		a.Out.Warn("the title of issue %s could not be read and is left out: %s", refs.Ref(n), unreadable[n])
	}

	if len(unreadable) > 0 {
		return exit.Skipped
	}

	return exit.OK
}

// hintNoIssues says on stderr how a release without a single issue, but with
// pull requests that could have had one, can still show them: an empty list
// does not tell whether the titles name no issue or name it in another way.
// It only names the flags that are not on yet.
func (a *App) hintNoIssues(items []changes.Item, unlinked bool) {
	prs := 0

	for _, item := range items {
		if len(item.Issues) > 0 {
			return
		}

		if changes.Issueless(item) {
			prs++
		}
	}

	if prs == 0 {
		return
	}

	var hints []string

	if !slices.Contains(a.Link, linkClosing) {
		hints = append(hints, "--link closing also finds the issues they close on GitHub")
	}

	if !unlinked {
		hints = append(hints, "--unlinked lists the pull requests themselves")
	}

	noun := "pull requests"
	if prs == 1 {
		noun = "pull request"
	}

	message := fmt.Sprintf("no issue found for %d %s", prs, noun)
	if len(hints) > 0 {
		message += "; " + strings.Join(hints, ", ")
	}

	a.Out.Info("%s", message)
}

// checkIssueRepoFlags rejects a --scope-issue-repo or --relative-to that is
// not OWNER/REPO; an empty value is a flag that was not given.
func checkIssueRepoFlags(scopeIssueRepo, relativeTo string) error {
	for _, f := range []struct{ name, value string }{
		{"--" + flagScopeIssueRepo, scopeIssueRepo},
		{"--" + flagRelativeTo, relativeTo},
	} {
		if f.value != "" && !isOwnerRepo(f.value) {
			return fmt.Errorf("%w: %s %q (an issue reference takes OWNER/REPO, without a host)",
				releasechanges.ErrInvalidRepoRef, f.name, f.value)
		}
	}

	return nil
}

// issueRefs returns the references of release, with --scope-issue-repo and
// --relative-to defaulting to the source repository.
func issueRefs(release changes.Release, scopeIssueRepo, relativeTo string) render.IssueRefs {
	refs := render.IssueRefs{IssueRepo: release.Repo, SourceRepo: release.Repo, RelativeTo: release.Repo}

	if scopeIssueRepo != "" {
		refs.IssueRepo = scopeIssueRepo
	}

	if relativeTo != "" {
		refs.RelativeTo = relativeTo
	}

	return refs
}

// isOwnerRepo reports whether ref is OWNER/REPO: an issue reference has no
// host, so HOST/OWNER/REPO is not accepted here.
func isOwnerRepo(ref string) bool {
	return strings.Count(ref, "/") == 1 && isRepoRef(ref)
}
