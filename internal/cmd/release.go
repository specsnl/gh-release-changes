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
)

// loadRelease is the extraction step every rendering command shares: fetch the
// generated notes for tag, parse them, and warn about unclassified items on
// stderr. Unclassified items are shown, never dropped, and do not change the
// exit code; enforcing the title format is the PR-title check's job.
//
// With --link closing the items also get the issues their pull requests close
// in issueRepo (OWNER/REPO, or "" for the source repository): the repository
// the digit scopes point at, so both sources number the same issues.
func (a *App) loadRelease(ctx context.Context, tag, issueRepo string) (changes.Release, error) {
	release, _, err := a.loadReleaseNotes(ctx, tag, issueRepo, "")

	return release, err
}

// loadReleaseNotes is [App.loadRelease] with the generated notes the release
// was parsed from, for describe, which also needs what is not an item.
//
// draftTarget is the branch or commit a draft release makes its tag from, as
// that tag may not exist yet, or "" for a tag that has to exist.
func (a *App) loadReleaseNotes(ctx context.Context, tag, issueRepo, draftTarget string) (changes.Release, string, error) {
	source, err := a.NewNotesSource(a.Repo)
	if err != nil {
		return changes.Release{}, "", err
	}

	previousTag, err := a.previousTag(ctx, tag)
	if err != nil {
		return changes.Release{}, "", err
	}

	var notes github.Notes
	if draftTarget == "" {
		notes, err = source.GenerateNotes(ctx, tag, previousTag)
	} else {
		notes, err = source.GenerateDraftNotes(ctx, tag, previousTag, draftTarget)
	}

	if err != nil {
		return changes.Release{}, "", err
	}

	release := changes.Release{
		Repo:        source.Repo(),
		Tag:         tag,
		PreviousTag: notes.PreviousTag,
		Items:       changes.Parse(notes.Body),
	}

	a.warnUnclassified(release.Items)

	if slices.Contains(a.Link, linkClosing) {
		if err := a.linkClosing(ctx, release, issueRepo); err != nil {
			return changes.Release{}, "", err
		}
	}

	return release, notes.Body, nil
}

// linkClosing adds the issues the release's pull requests close to its items.
func (a *App) linkClosing(ctx context.Context, release changes.Release, issueRepo string) error {
	if issueRepo == "" {
		issueRepo = release.Repo
	}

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
