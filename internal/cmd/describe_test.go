package cmd_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/cmd"
	"github.com/specsnl/gh-release-changes/internal/github"
	"github.com/specsnl/gh-release-changes/internal/releasechanges"
	"github.com/specsnl/gh-release-changes/internal/render"
)

const releaseURL = "https://github.com/example-org/web-components/releases/tag/v2.0.0"

// fakeRelease is a DescriptionTarget with one release, or err.
type fakeRelease struct {
	body  string
	draft bool
	err   error

	written *string
}

func (f *fakeRelease) Release(_ context.Context, tag string) (github.Release, error) {
	return github.Release{ID: 7, Tag: tag, Body: f.body, URL: releaseURL, Draft: f.draft, Target: "main"}, f.err
}

func (f *fakeRelease) UpdateReleaseBody(_ context.Context, id int64, body string) (github.Release, error) {
	if id != 7 {
		return github.Release{}, fmt.Errorf("wrote release %d, want 7", id)
	}

	f.written = &body

	return github.Release{ID: id, Body: body, URL: releaseURL}, nil
}

func (f *fakeRelease) Repo() string { return fixtureRepo }

// describeApp returns an App over the final fixture whose release has the
// description body.
func describeApp(t *testing.T, body string) (*cmd.App, *fakeRelease, string) {
	t.Helper()

	notes := fixtureNotes(t, "final")
	release := &fakeRelease{body: body}

	app := appWith(notes)
	app.NewDescriptionTarget = func(string) (cmd.DescriptionTarget, error) { return release, nil }

	return app, release, notes.notes.Body
}

func TestDescribe_Writes(t *testing.T) {
	app, release, notes := describeApp(t, "")
	release.body = "Hello.\n\n" + notes

	_, stdout, stderr, err := runApp(t, app, nil, "describe", "v2.0.0", "--yes")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	if release.written == nil {
		t.Fatal("nothing was written")
	}

	got := *release.written

	if !strings.HasPrefix(got, "Hello.\n\n"+render.GeneratedStart+"\n## What's Changed\n\n### Features\n") {
		t.Errorf("the description does not start with the text and the grouped list:\n%s", got)
	}

	for _, want := range []string{"\n## New Contributors\n\n* @dave made", "\n**Full Changelog**: https://"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("the description has %q %d times, want once:\n%s", want, strings.Count(got, want), got)
		}
	}

	if stdout != releaseURL+"\n" {
		t.Errorf("stdout = %q, want the release's URL", stdout)
	}

	if !strings.Contains(stderr, "info: updated the description of "+fixtureRepo+" v2.0.0") {
		t.Errorf("stderr = %q, want the update reported", stderr)
	}

	// A second run finds nothing to write, also once GitHub has turned the line
	// endings into CRLF.
	release.body, release.written = strings.ReplaceAll(got, "\n", "\r\n"), nil

	_, stdout, stderr, err = runApp(t, app, nil, "describe", "v2.0.0")
	if err != nil {
		t.Fatalf("a second describe: %v", err)
	}

	if release.written != nil || stdout != releaseURL+"\n" || !strings.Contains(stderr, "is up to date") {
		t.Errorf("a second run wrote %v; stdout, stderr = %q, %q", release.written, stdout, stderr)
	}
}

// A draft can be for a tag that is only made when it is published, so its notes
// go up to the target of the draft. A published release has its tag.
func TestDescribe_Draft(t *testing.T) {
	for _, draft := range []bool{true, false} {
		notes := fixtureNotes(t, "final")
		release := &fakeRelease{draft: draft}

		app := appWith(notes)
		app.NewDescriptionTarget = func(string) (cmd.DescriptionTarget, error) { return release, nil }

		if _, _, _, err := runApp(t, app, nil, "--previous-tag", "v1.0.0", "describe", "v2.0.0", "--yes"); err != nil {
			t.Fatalf("describe: %v", err)
		}

		if release.written == nil {
			t.Error("nothing was written")
		}

		want := ""
		if draft {
			want = "main"
		}

		if notes.target != want || notes.tag != "v2.0.0" || notes.previousTag != "v1.0.0" {
			t.Errorf("draft %t: notes for %s since %s up to %q, want up to %q", draft, notes.tag, notes.previousTag, notes.target, want)
		}
	}
}

func TestDescribe_DryRun(t *testing.T) {
	app, release, _ := describeApp(t, "Hello.\n")

	_, stdout, stderr, err := runApp(t, app, nil, "describe", "v2.0.0", "--dry-run")
	if err != nil {
		t.Fatalf("describe: %v", err)
	}

	if release.written != nil {
		t.Error("a dry run wrote the description")
	}

	if !strings.HasPrefix(stdout, "Hello.\n\n"+render.GeneratedStart) || !strings.HasSuffix(stdout, render.GeneratedEnd+"\n") {
		t.Errorf("stdout is not the complete description:\n%s", stdout)
	}

	for _, want := range []string{"warning: the description of v2.0.0 has no generated list", "info: dry run: would update"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want %q", stderr, want)
		}
	}
}

func TestDescribe_Asks(t *testing.T) {
	for _, answer := range []bool{true, false} {
		app, release, _ := describeApp(t, "")

		var asked string

		app.Confirm = func(_ context.Context, question string) (bool, error) {
			asked = question

			return answer, nil
		}

		_, _, stderr, err := runApp(t, app, nil, "describe", "v2.0.0")
		if err != nil {
			t.Fatalf("describe: %v", err)
		}

		if want := "Update the description of " + fixtureRepo + " v2.0.0?"; asked != want {
			t.Errorf("question = %q, want %q", asked, want)
		}

		if !strings.Contains(stderr, "## What's Changed") {
			t.Error("the description was not shown before the question")
		}

		if (release.written != nil) != answer {
			t.Errorf("answered %t, written = %v", answer, release.written)
		}
	}
}

func TestDescribe_Failures(t *testing.T) {
	t.Run("no terminal", func(t *testing.T) {
		app, release, _ := describeApp(t, "")

		_, stdout, _, err := runApp(t, app, nil, "describe", "v2.0.0")
		if !errors.Is(err, releasechanges.ErrInteractiveRequired) || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("error = %v, want ErrInteractiveRequired naming --yes", err)
		}

		if release.written != nil || stdout != "" {
			t.Errorf("a failed run wrote %v, stdout %q", release.written, stdout)
		}
	})

	t.Run("no release", func(t *testing.T) {
		app, release, _ := describeApp(t, "")
		release.err = fmt.Errorf("%w: v2.0.0", releasechanges.ErrReleaseNotFound)

		if _, _, _, err := runApp(t, app, nil, "describe", "v2.0.0", "--yes"); !errors.Is(err, releasechanges.ErrReleaseNotFound) {
			t.Errorf("error = %v, want ErrReleaseNotFound", err)
		}
	})
}
