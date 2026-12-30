package cmd

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/github"
	"github.com/specsnl/gh-release-changes/internal/semver"
	"github.com/specsnl/gh-release-changes/internal/util/exit"
)

// loadedRelease is a release, with what loading it left for the command.
type loadedRelease struct {
	changes.Release

	// notes is the generated body the release was parsed from, for describe,
	// which also needs what is not an item.
	notes string

	// skipped is [exit.Skipped] when a reference in a title could not be
	// checked, and [exit.OK] otherwise. The command adds it to its own outcome.
	skipped exit.Code
}

// loadRelease is the extraction step every rendering command shares: fetch the
// generated notes for tag, parse them, and warn about unclassified items on
// stderr. Unclassified items are shown, never dropped, and do not change the
// exit code; enforcing the title format is the PR-title check's job.
//
// issueRepo (OWNER/REPO, or "" for the source repository) is the repository
// the issue scopes of the titles point at. The other issues are added in that
// repository too, as an item has numbers and no repositories: the #N and GH-N
// references of the titles that are issues, and with --link closing the issues
// the pull requests close.
func (a *App) loadRelease(ctx context.Context, tag, issueRepo string) (loadedRelease, error) {
	return a.loadDraftRelease(ctx, tag, issueRepo, "")
}

// loadDraftRelease is [App.loadRelease] for a release that may be a draft.
// draftTarget is the branch or commit a draft makes its tag from, as that tag
// may not exist yet, or "" for a tag that has to exist.
func (a *App) loadDraftRelease(ctx context.Context, tag, issueRepo, draftTarget string) (loadedRelease, error) {
	source, err := a.NewNotesSource(a.Repo)
	if err != nil {
		return loadedRelease{}, err
	}

	previousTag, err := a.previousTag(ctx, tag)
	if err != nil {
		return loadedRelease{}, err
	}

	var notes github.Notes
	if draftTarget == "" {
		notes, err = source.GenerateNotes(ctx, tag, previousTag)
	} else {
		notes, err = source.GenerateDraftNotes(ctx, tag, previousTag, draftTarget)
	}

	if err != nil {
		return loadedRelease{}, err
	}

	release := loadedRelease{
		Repo:        source.Repo(),
		Tag:         tag,
		PreviousTag: notes.PreviousTag,
		Items:       changes.Parse(notes.Body),
		notes:       notes.Body,
	}

	a.warnUnclassified(release.Items)

	if issueRepo == "" {
		issueRepo = release.Repo
	}

	release.skipped, err = a.linkCandidates(ctx, release.Release, issueRepo)
	if err != nil {
		return loadedRelease{}, err
	}

	if slices.Contains(a.Link, linkClosing) {
		if err := a.linkClosing(ctx, release.Release, issueRepo); err != nil {
			return loadedRelease{}, err
		}
	}

	return release, nil
}

// outcome is the error a command that rendered its product returns: nil for
// [exit.OK], and a silent carrier for any other code.
func outcome(code exit.Code) error {
	if code == exit.OK {
		return nil
	}

	return &exit.Err{Code: code}
}

// linkCandidates adds the #N and GH-N references of the titles that GitHub
// says are issues. One it does not answer about is left out with a warning,
// and makes the outcome [exit.Skipped].
//
// Such a reference is to the pull request's own repository. When the issues
// are in another one, its number means something else there, so they are all
// left out without asking.
func (a *App) linkCandidates(ctx context.Context, release changes.Release, issueRepo string) (exit.Code, error) {
	candidates := changes.Candidates(release.Items)
	if len(candidates) == 0 {
		return exit.OK, nil
	}

	if !strings.EqualFold(issueRepo, release.Repo) {
		slog.Debug("references in titles outside the issue repository left out",
			"repo", release.Repo, "issue_repo", issueRepo, "numbers", candidates)

		return exit.OK, nil
	}

	source, err := a.NewCandidateSource(a.Repo)
	if err != nil {
		return exit.OK, err
	}

	check, err := source.CheckIssues(ctx, candidates)
	if err != nil {
		return exit.OK, err
	}

	changes.LinkCandidates(release.Items, check.Issues)

	for _, n := range sortedKeys(check.Unreadable) {
		a.Out.Warn("#%d in a title could not be checked and is left out: %s", n, check.Unreadable[n])
	}

	if len(check.Unreadable) > 0 {
		return exit.Skipped, nil
	}

	return exit.OK, nil
}

// linkClosing adds the issues the release's pull requests close to its items.
func (a *App) linkClosing(ctx context.Context, release changes.Release, issueRepo string) error {
	prs := make([]int, len(release.Items))
	for i, item := range release.Items {
		prs[i] = item.PR
	}

	var closing map[int][]int

	if len(prs) > 0 {
		source, err := a.NewClosingSource(a.Repo)
		if err != nil {
			return err
		}

		closing, err = source.ClosingIssues(ctx, issueRepo, prs)
		if err != nil {
			return err
		}
	}

	changes.LinkClosing(release.Items, closing)

	return nil
}

// previousTag is the base to generate the notes against: --previous-tag, the
// previous final release with --since-final, or "" to let GitHub choose. When
// --since-final finds no older final release, GitHub chooses after all, and an
// info line says so.
func (a *App) previousTag(ctx context.Context, tag string) (string, error) {
	if !a.SinceFinal {
		return a.PreviousTag, nil
	}

	source, err := a.NewTagSource(a.Repo)
	if err != nil {
		return "", err
	}

	tags, err := source.Tags(ctx)
	if err != nil {
		return "", err
	}

	if final, ok := semver.PreviousFinal(tags, tag); ok {
		slog.Debug("previous final release", "tag", tag, "previous_tag", final)

		return final, nil
	}

	if _, ok := semver.Parse(tag); !ok {
		a.Out.Info("%s is not a semantic version, so --since-final has no final release to compare with; using the tag GitHub picks", tag)
	} else {
		a.Out.Info("no final release is older than %s; using the tag GitHub picks", tag)
	}

	return "", nil
}

func (a *App) warnUnclassified(items []changes.Item) {
	var prs []string

	for _, item := range items {
		if item.Group == changes.GroupUnclassified {
			prs = append(prs, "#"+strconv.Itoa(item.PR))
		}
	}

	if len(prs) == 0 {
		return
	}

	noun := "pull requests have titles"
	if len(prs) == 1 {
		noun = "pull request has a title"
	}

	a.Out.Warn("%d %s outside the <type>[(<scopes>)][!]: <subject> format, listed as unclassified: %s",
		len(prs), noun, strings.Join(prs, ", "))
}
