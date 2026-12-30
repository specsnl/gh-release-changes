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
// "New Contributors" is kept from the generated part when notes has none:
// GitHub leaves it out when it generates the notes of an older release again.
// What is outside that part stays where it is, so it is not taken over.
func Describe(existing, notes string, items []changes.Item) (string, DescriptionKept) {
	start, end, ok := generatedPart(existing)
	if !ok {
		existing = withoutMarkers(existing)
		start, end, ok = changes.GeneratedList(existing, notes)
	}

	trailer := changes.ParseTrailer(notes)
	if len(trailer.NewContributors) == 0 {
		trailer.NewContributors = changes.ParseTrailer(existing[start:end]).NewContributors
	}

	body := Description(items, trailer)

	if ok {
		return existing[:start] + strings.TrimSuffix(body, "\n") + existing[end:], KeptAround
	}

	if existing = strings.TrimRight(existing, "\r\n"); strings.TrimSpace(existing) == "" {
		return body, KeptAround
	}

	return existing + "\n\n" + body, KeptAbove
}

// withoutMarkers takes the markers out of a description that has no complete
// pair, with the line they are on when nothing else is. Next to the new pair, a
// later run would take one that stays for the start or the end of that pair.
func withoutMarkers(description string) string {
	var b strings.Builder

	for line := range strings.Lines(description) {
		rest := strings.NewReplacer(GeneratedStart, "", GeneratedEnd, "").Replace(line)
		if rest == line || strings.TrimSpace(rest) != "" {
			b.WriteString(rest)
		}
	}

	return b.String()
}
