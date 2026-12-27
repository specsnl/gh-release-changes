package render

import (
	"strings"

	"github.com/specsnl/gh-release-changes/internal/changes"
)

// Description renders the generated part of a release description, between
// [GeneratedStart] and [GeneratedEnd]: the list of [Sort], and the trailer
// GitHub writes below its own list.
func Description(items []changes.Item, trailer changes.Trailer) string {
	var b strings.Builder

	b.WriteString(GeneratedStart + "\n")
	b.WriteString(Sort(items))

	if len(trailer.NewContributors) > 0 {
		b.WriteString("\n## New Contributors\n\n" + strings.Join(trailer.NewContributors, "\n") + "\n")
	}

	if trailer.FullChangelog != "" {
		b.WriteString("\n" + trailer.FullChangelog + "\n")
	}

	b.WriteString(GeneratedEnd + "\n")

	return b.String()
}

// DescriptionKept says what [Describe] did with the existing description.
type DescriptionKept int

const (
	// KeptAround is a generated part replaced in place, with everything around
	// it kept; also an empty description, which has nothing to keep.
	KeptAround DescriptionKept = iota

	// KeptAbove is a description without a generated part that could be told
	// apart from what somebody wrote: all of it is kept, above the new part.
	KeptAbove
)

// Describe returns the new description of a release: existing, with its
// generated part — between the markers, or a list nobody edited, see
// [changes.GeneratedList] — replaced by one for items. notes is the
// generate-notes body the items were parsed from.
//
// "New Contributors" is kept from existing when notes has none: GitHub leaves
// it out when it generates the notes of an older release again.
func Describe(existing, notes string, items []changes.Item) (string, DescriptionKept) {
	trailer := changes.ParseTrailer(notes)
	if len(trailer.NewContributors) == 0 {
		trailer.NewContributors = changes.ParseTrailer(existing).NewContributors
	}

	body := Description(items, trailer)

	if strings.TrimSpace(existing) == "" {
		return body, KeptAround
	}

	updated, replaced := ReplaceGenerated(existing, body)
	if replaced {
		return updated, KeptAround
	}

	if start, end, ok := changes.GeneratedList(existing, notes); ok {
		return existing[:start] + strings.TrimSuffix(body, "\n") + existing[end:], KeptAround
	}

	return updated, KeptAbove
}
