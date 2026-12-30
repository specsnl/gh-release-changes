package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/specsnl/gh-release-changes/internal/github"
	"github.com/specsnl/gh-release-changes/internal/releasechanges"
	"github.com/specsnl/gh-release-changes/internal/render"
)

const describeLong = `Put the grouped "What's Changed" list in the description of an existing
GitHub release, with GitHub's "New Contributors" and "Full Changelog" below it.

The list goes between <!-- gh-release-changes:start --> and
<!-- gh-release-changes:end --> markers, and a later run rewrites only that
part, so an introduction written above it stays. Without the markers, a list
that GitHub generated is replaced and the text around it stays. When there is
no such list, or somebody edited it, the whole description is kept and the
new list goes below it, with a warning.

Only the description changes. The release has to exist, published or draft;
describe never creates or publishes one.

On a terminal the description is shown and confirmed before it is written;
--yes writes without asking, and --dry-run prints it and writes nothing. The
release's URL is printed on stdout.`

// newDescribeCmd writes the grouped list to the release's description.
func newDescribeCmd(app *App) *cobra.Command {
	var dryRun, yes bool

	cmd := &cobra.Command{
		Use:   "describe [<tag>]",
		Short: "Put the grouped list in the description of a GitHub release",
		Long:  describeLong,
		Args:  tagArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			tag, err := app.resolveTag(cmd, args)
			if err != nil {
				return err
			}

			target, err := app.NewDescriptionTarget(app.Repo)
			if err != nil {
				return err
			}

			existing, err := target.Release(cmd.Context(), tag)
			if err != nil {
				return err
			}

			var draftTarget string
			if existing.Draft {
				draftTarget = existing.Target
			}

			release, err := app.loadDraftRelease(cmd.Context(), tag, "", draftTarget)
			if err != nil {
				return err
			}

			body, kept := render.Describe(existing.Body, release.notes, release.Items)
			if kept == render.KeptAbove {
				app.Out.Warn("the description of %s has no generated list, or one that was edited; it is kept, and the new list goes below it", tag)
			}

			w := descriptionWrite{target: target, existing: existing, body: body}

			if dryRun {
				err = app.printDescription(w)
			} else {
				err = app.writeDescription(cmd.Context(), w, yes)
			}

			if err != nil {
				return err
			}

			return outcome(release.skipped)
		},
	}

	flags := cmd.Flags()
	flags.BoolVar(&dryRun, "dry-run", false, "Print the new description, and write nothing")
	flags.BoolVar(&yes, "yes", false, "Write the description without asking")
	cmd.MarkFlagsMutuallyExclusive("dry-run", "yes")

	return cmd
}

// descriptionWrite is what a run writes: body as the description of existing.
type descriptionWrite struct {
	target   DescriptionTarget
	existing github.Release
	body     string
}

func (w descriptionWrite) subject() string {
	return "the description of " + w.target.Repo() + " " + w.existing.Tag
}

// unchanged ignores the line endings, which are CRLF once a description was
// edited on GitHub, and the newlines at the end.
func (w descriptionWrite) unchanged() bool {
	normal := func(s string) string {
		return strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	}

	return normal(w.existing.Body) == normal(w.body)
}

// printDescription is --dry-run: the description on stdout, what would happen
// to it on stderr.
func (a *App) printDescription(w descriptionWrite) error {
	if w.unchanged() {
		a.Out.Info("dry run: %s is up to date", w.subject())
	} else {
		a.Out.Info("dry run: would update %s", w.subject())
	}

	_, err := io.WriteString(a.Stdout, strings.TrimRight(w.body, "\r\n")+"\n")

	return err
}

// writeDescription writes the description, after asking unless yes, and prints
// the release's URL.
func (a *App) writeDescription(ctx context.Context, w descriptionWrite, yes bool) error {
	if w.unchanged() {
		a.Out.Info("%s is up to date", w.subject())

		_, err := fmt.Fprintln(a.Stdout, w.existing.URL)

		return err
	}

	if !yes {
		if !a.canConfirm() {
			return fmt.Errorf("%w: pass --yes to write the description without asking, or --dry-run to print it",
				releasechanges.ErrInteractiveRequired)
		}

		if _, err := fmt.Fprintf(a.Stderr, "%s\n", w.body); err != nil {
			return err
		}

		ok, err := a.ask(ctx, "Update "+w.subject()+"?")
		if err != nil {
			return err
		}

		if !ok {
			a.Out.Info("nothing written")

			return nil
		}
	}

	release, err := w.target.UpdateReleaseBody(ctx, w.existing.ID, w.body)
	if err != nil {
		return err
	}

	a.Out.Info("updated %s", w.subject())

	_, err = fmt.Fprintln(a.Stdout, release.URL)

	return err
}
