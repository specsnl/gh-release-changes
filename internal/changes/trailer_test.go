package changes_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/changes"
)

const (
	changeA      = "* feat: a by @alice in https://github.com/o/r/pull/1\n"
	changeB      = "* fix!: b by @bob in https://github.com/o/r/pull/2\n"
	contributors = "## New Contributors\n* @bob made their first contribution in https://github.com/o/r/pull/2\n"
	changelog    = "**Full Changelog**: https://github.com/o/r/compare/v1...v2"

	// notes is what GitHub generates now: without the contributors it had when
	// the release was made.
	notes = "## What's Changed\n" + changeA + changeB + "\n\n" + changelog
)

func TestParseTrailer(t *testing.T) {
	got := changes.ParseTrailer("## What's Changed\r\n" + changeA + "\r\n" + strings.ReplaceAll(contributors, "\n", "\r\n") + "\r\n" + changelog)

	if want := []string{"* @bob made their first contribution in https://github.com/o/r/pull/2"}; !slices.Equal(got.NewContributors, want) {
		t.Errorf("NewContributors = %q, want %q", got.NewContributors, want)
	}

	if got.FullChangelog != changelog {
		t.Errorf("FullChangelog = %q, want %q", got.FullChangelog, changelog)
	}

	if got := changes.ParseTrailer("nothing here"); got.NewContributors != nil || got.FullChangelog != "" {
		t.Errorf("ParseTrailer without a trailer = %+v, want it empty", got)
	}
}

func TestGeneratedList_FindsAListNobodyEdited(t *testing.T) {
	const comment = "<!-- Release notes generated using configuration in .github/release.yml at v2 -->\n"

	for _, tc := range []struct{ name, before, list, after string }{
		{"as generated now", "", notes, ""},
		{"with the contributors of back then", "", "## What's Changed\n" + changeA + changeB + "\n" + contributors + "\n" + changelog, ""},
		{"only a part of the range", "", "## What's Changed\n" + changeB + "\n" + changelog, ""},
		{"text around it", "Hello.\n\n", notes, "\n\nThanks!\n"},
		{"the comment of a release.yml", "Hello.\n\n", comment + notes, "\n"},
		{"a comment that is not above it", comment + "Hello.\n", notes, ""},
		{
			"the sort command's", "Hello.\n\n",
			"## What's Changed\n\n### Features\n\n" + changeA + "\n### Bug fixes\n\n* **Breaking:** " + strings.TrimSuffix(changeB[2:], "\n"), "\n",
		},
		{"no changes", "Hello.\n\n", changelog, "\n"},
		{"the sort command's, no changes", "Hello.\n\n", "## What's Changed\n\nNo changes.", "\n\nBye.\n"},
		{"a heading right below it", "", "## What's Changed\n" + changeA + strings.TrimSuffix(changeB, "\n"), "\n## Upgrading\n- Run it.\n"},
		{"a heading like one of sort's below it", "", "## What's Changed\n" + strings.TrimSuffix(changeA, "\n"), "\n\n### Features\n\nOurs.\n"},
		{"a list below the changelog", "", notes, "\n\n- and more\n"},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			t.Run(tc.name+map[string]string{"\n": "", "\r\n": ", CRLF"}[eol], func(t *testing.T) {
				crlf := func(s string) string { return strings.ReplaceAll(s, "\n", eol) }
				description := crlf(tc.before + tc.list + tc.after)

				start, end, ok := changes.GeneratedList(description, notes)
				if !ok {
					t.Fatal("the list was not found")
				}

				if got := description[start:end]; got != crlf(tc.list) {
					t.Errorf("list = %q, want %q", got, crlf(tc.list))
				}
			})
		}
	}
}

func TestGeneratedList_LeavesAnEditedListAlone(t *testing.T) {
	const edited = "* feat: a much nicer title by @alice in https://github.com/o/r/pull/1\n"

	for name, description := range map[string]string{
		"nothing generated":           "Hello.\n",
		"empty":                       "",
		"a title edited":              "## What's Changed\n" + edited + changeB + "\n" + changelog,
		"the last title edited":       "## What's Changed\n" + changeB + edited,
		"a line of their own":         "## What's Changed\n" + changeA + "* and more\n" + changeB,
		"a line at the end":           "## What's Changed\n" + changeA + changeB + "* and more\n\n" + changelog,
		"an item at the end":          "## What's Changed\n" + changeA + changeB + "* and more\n",
		"an item after a blank line":  "## What's Changed\n" + changeA + changeB + "\n- and more\n",
		"text in the last item":       "## What's Changed\n" + changeA + changeB + "\n  See the docs.\n",
		"text right below the list":   "## What's Changed\n" + changeA + changeB + "and more\n",
		"their own list":              "Intro.\n\n## What's Changed\n- Added X\n- Fixed Y\n\n## Upgrading\nRun it.\n",
		"their own list, in groups":   "## What's Changed\n\n### Features\n\n* Added X\n",
		"their own text":              "## What's Changed\n\nEverything.\n",
		"only the heading":            "## What's Changed\n",
		"a heading of their own":      "## What's Changed\n### Highlights\n" + changeA + changeB,
		"the heading edited":          "## Changes\n" + changeA + changeB + "\n" + changelog,
		"a list twice":                notes + "\n\nand\n\n" + notes,
		"a change outside the range":  "## What's Changed\n* fix: old by @bob in https://github.com/o/r/pull/9\n" + changeA,
		"another heading's changelog": "## Changelog\n* 1234567 feat: a\n",
	} {
		t.Run(name, func(t *testing.T) {
			if start, end, ok := changes.GeneratedList(description, notes); ok {
				t.Errorf("found %q, want nothing", description[start:end])
			}
		})
	}
}
