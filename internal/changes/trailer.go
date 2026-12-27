package changes

import (
	"regexp"
	"slices"
	"strings"
)

const (
	whatsChanged    = "## What's Changed"
	newContributors = "## New Contributors"
	fullChangelog   = "**Full Changelog**: "

	// configComment starts the comment GitHub puts above the notes when the
	// repository has a .github/release.yml.
	configComment = "<!-- Release notes generated using configuration in "
)

// BreakingMarker prefixes the line of a breaking change in the grouped list, so
// it stands out while the title itself stays as written.
const BreakingMarker = "**Breaking:** "

// contributorRe matches `* @<login> made their first contribution in <pr-url>`.
var contributorRe = regexp.MustCompile(`^\* @\S+ made their first contribution in https?://\S+/pull/\d+$`)

// Trailer is what GitHub writes below the list of changes.
type Trailer struct {
	// NewContributors are the lines of that section, without its heading.
	NewContributors []string

	// FullChangelog is the line with the link to the comparison, or "".
	FullChangelog string
}

// ParseTrailer reads the trailer of a generate-notes body, or of a release
// description that holds one.
func ParseTrailer(body string) Trailer {
	var t Trailer

	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)

		switch {
		case contributorRe.MatchString(line):
			t.NewContributors = append(t.NewContributors, line)
		case strings.HasPrefix(line, fullChangelog):
			t.FullChangelog = line
		}
	}

	return t
}

// GeneratedList finds the list of changes in description that nobody edited —
// GitHub's own, or the one the sort command prints — and returns where it is,
// as description[start:end].
//
// The whole text is not compared with notes, the body generate-notes returns
// now: GitHub leaves out "New Contributors" when it generates the notes of an
// older release again. The list is recognised line by line instead, and every
// change in it has to be in notes. One that is not was edited, or is outside
// the range of notes; ok is then false, as there is no telling the two apart.
func GeneratedList(description, notes string) (start, end int, ok bool) {
	generated := map[string]bool{}
	for line := range strings.Lines(notes) {
		generated[strings.TrimSpace(line)] = true
	}

	start = -1

	var (
		offset, commentStart = 0, -1
		onlyChangelog        = !hasLine(description, whatsChanged)
		closed               bool
	)

	for raw := range strings.Lines(description) {
		line, lineStart := strings.TrimSpace(raw), offset
		offset += len(raw)
		lineEnd := lineStart + len(strings.TrimRight(raw, "\r\n"))

		switch {
		case line == "":
		case start < 0 && strings.HasPrefix(line, configComment):
			commentStart = lineStart
		case start < 0 && (line == whatsChanged || onlyChangelog && strings.HasPrefix(line, fullChangelog)):
			start, end = lineStart, lineEnd
			if commentStart >= 0 {
				start = commentStart
			}
		case start < 0 && isListLine(line):
			// A list without the heading above it: somebody took it out.
			return 0, 0, false
		case start < 0:
			commentStart = -1
		case !closed && isGenerated(line, generated):
			end = lineEnd
		case isListLine(line):
			// A part of the list below something that is not: it was edited.
			return 0, 0, false
		default:
			closed = true
		}
	}

	return max(start, 0), end, start >= 0
}

func hasLine(text, want string) bool {
	for line := range strings.Lines(text) {
		if strings.TrimSpace(line) == want {
			return true
		}
	}

	return false
}

// isGenerated reports whether line, in a list of changes, is one that GitHub or
// the sort command wrote.
func isGenerated(line string, generated map[string]bool) bool {
	if generated[line] || line == newContributors || contributorRe.MatchString(line) || strings.HasPrefix(line, fullChangelog) {
		return true
	}

	if title, ok := strings.CutPrefix(line, "### "); ok {
		return slices.ContainsFunc(Groups, func(g Group) bool { return g.Title() == title })
	}

	title, ok := strings.CutPrefix(line, "* "+BreakingMarker)

	return ok && generated["* "+title]
}

// isListLine reports whether line belongs to a list of changes, edited or not.
func isListLine(line string) bool {
	return line == whatsChanged || line == newContributors || strings.HasPrefix(line, fullChangelog) ||
		lineRe.MatchString(line) || contributorRe.MatchString(line)
}
