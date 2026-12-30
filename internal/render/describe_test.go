package render_test

import (
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/render"
)

const (
	describeChange = "* feat: a by @alice in https://github.com/o/r/pull/1\n"
	describeNew    = "## New Contributors\n* @alice made their first contribution in https://github.com/o/r/pull/1\n"
	describeLink   = "**Full Changelog**: https://github.com/o/r/compare/v1...v2"
	describeNotes  = "## What's Changed\n" + describeChange + "\n" + describeLink

	describeList  = "## What's Changed\n\n### Features\n\n" + describeChange
	describeBlock = render.GeneratedStart + "\n" + describeList + "\n" + describeLink + "\n" + render.GeneratedEnd
)

func TestDescribe(t *testing.T) {
	withNew := strings.Replace(describeBlock, "\n"+describeLink,
		"\n"+strings.Replace(describeNew, "\n", "\n\n", 1)+"\n"+describeLink, 1)

	for _, tc := range []struct {
		name, existing, notes, want string
		kept                        render.DescriptionKept
	}{
		{"empty", "", describeNotes, describeBlock + "\n", render.KeptAround},
		{"blank", "\r\n", describeNotes, describeBlock + "\n", render.KeptAround},
		{"GitHub's list", describeNotes, describeNotes, describeBlock, render.KeptAround},
		{"text around GitHub's list", "Hello.\r\n\r\n" + describeNotes + "\r\n\r\nBye.", describeNotes, "Hello.\r\n\r\n" + describeBlock + "\r\n\r\nBye.", render.KeptAround},
		{
			"text around the markers", "Hello.\n\n" + render.GeneratedStart + "\nold\n" + render.GeneratedEnd + "\n\nBye.\n",
			describeNotes, "Hello.\n\n" + describeBlock + "\n\nBye.\n", render.KeptAround,
		},
		{"only text", "Hello.\n", describeNotes, "Hello.\n\n" + describeBlock + "\n", render.KeptAbove},
		{
			"an edited list", "## What's Changed\n* mine\n" + describeChange, describeNotes,
			"## What's Changed\n* mine\n" + describeChange + "\n" + describeBlock + "\n", render.KeptAbove,
		},
		{"new contributors, generated", "", "## What's Changed\n" + describeChange + "\n" + describeNew + "\n" + describeLink, withNew + "\n", render.KeptAround},
		{
			"new contributors, no longer generated", "## What's Changed\n" + describeChange + "\n" + describeNew + "\n" + describeLink,
			describeNotes, withNew, render.KeptAround,
		},
		{
			// They stay above, so a run that also put them in the new part would
			// add one more every time.
			"new contributors above an edited list", "## What's Changed\n* mine\n" + describeChange + "\n" + describeNew + "\n" + describeLink, describeNotes,
			"## What's Changed\n* mine\n" + describeChange + "\n" + describeNew + "\n" + describeLink + "\n\n" + describeBlock + "\n", render.KeptAbove,
		},
		{
			"new contributors above the markers", describeNew + "\n" + withNew, describeNotes,
			describeNew + "\n" + withNew, render.KeptAround,
		},
		{
			"their own list under GitHub's heading", "## What's Changed\n- Added X\n", describeNotes,
			"## What's Changed\n- Added X\n\n" + describeBlock + "\n", render.KeptAbove,
		},
		{"the output of sort", render.Sort(changes.Parse(describeNotes)), describeNotes, describeBlock + "\n", render.KeptAround},
		{"the output of sort, no changes", render.Sort(nil), describeNotes, describeBlock + "\n", render.KeptAround},
		{
			"the end marker removed", "Hello.\n\n" + strings.TrimSuffix(describeBlock, render.GeneratedEnd), describeNotes,
			"Hello.\n\n" + describeBlock + "\n", render.KeptAround,
		},
		{
			"the start marker removed", strings.TrimPrefix(describeBlock, render.GeneratedStart+"\n") + "\n\nBye.", describeNotes,
			describeBlock + "\n\nBye.", render.KeptAround,
		},
		{
			// With the old marker still there, the second run would replace
			// everything from it on.
			"an edited list with the end marker removed", render.GeneratedStart + "\n## What's Changed\n* mine\n" + describeChange, describeNotes,
			"## What's Changed\n* mine\n" + describeChange + "\n" + describeBlock + "\n", render.KeptAbove,
		},
		{
			"a marker in a line of text", "Hello. " + render.GeneratedStart + "\n", describeNotes,
			"Hello. \n\n" + describeBlock + "\n", render.KeptAbove,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, kept := render.Describe(tc.existing, tc.notes, changes.Parse(tc.notes))
			if got != tc.want || kept != tc.kept {
				t.Errorf("Describe = %d,\n%s\nwant %d,\n%s", kept, got, tc.kept, tc.want)
			}

			// Running it again, with the notes GitHub generates later, changes
			// nothing.
			if again, kept := render.Describe(got, describeNotes, changes.Parse(tc.notes)); again != got || kept != render.KeptAround {
				t.Errorf("a second Describe = %d,\n%s\nwant it unchanged", kept, again)
			}
		})
	}
}
