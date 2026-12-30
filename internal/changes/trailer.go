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

// NoChanges is the line the sort command prints for a release without changes.
const NoChanges = "No changes."

// GeneratedList finds the list of changes in description that GitHub wrote, or
// the sort command, and returns where it is, as description[start:end].
//
// The whole text is not compared with notes, the body generate-notes returns
// now: GitHub leaves out "New Contributors" when it generates the notes of an
// older release again. The list is recognised line by line instead, and every
// change in it has to be in notes. One that is not was edited, or is outside
// the range of notes; ok is then false, as there is no telling the two apart.
// So it is when somebody added to the list, or wrote their own below its
// heading. A line somebody took out cannot be seen: the list of an earlier
// candidate is shorter too.
func GeneratedList(description, notes string) (start, end int, ok bool) {
	generated := map[string]bool{NoChanges: true}
	for line := range strings.Lines(notes) {
		generated[strings.TrimSpace(line)] = true
	}

	start = -1

	var (
		offset, commentStart = 0, -1
		onlyChangelog        = !hasLine(description, whatsChanged)
		last                 string // the last generated line
		blank, closed        bool
	)

	for raw := range strings.Lines(description) {
		line, lineStart := strings.TrimSpace(raw), offset
		offset += len(raw)
		lineEnd := lineStart + len(strings.TrimRight(raw, "\r\n"))

		switch {
		case line == "":
			blank = true

			continue
		case start < 0 && strings.HasPrefix(line, configComment):
			commentStart = lineStart
		case start < 0 && (line == whatsChanged || onlyChangelog && strings.HasPrefix(line, fullChangelog)):
			start = lineStart
			if commentStart >= 0 {
				start = commentStart
			}

			if line != whatsChanged {
				end = lineEnd
			}
		case start < 0 && isListLine(line):
			// A list without the heading above it: somebody took it out.
			return 0, 0, false
		case start < 0:
			commentStart = -1
		case !closed && isGenerated(line, generated):
			// A heading only belongs to the list with something below it.
			if !strings.HasPrefix(line, "#") {
				end = lineEnd
			}

			last = line
		case isListLine(line), !closed && continuesList(raw, last, blank):
			// A part of the list below something that is not, or something
			// added to its last item: it was edited.
			return 0, 0, false
		default:
			closed = true
		}

		blank = false
	}

	if end == 0 {
		return 0, 0, false
	}

	return start, end, true
}

// continuesList reports whether raw, a line below the generated line last, is
// in the same Markdown list: another item, or more text of the last one. blank
// is whether an empty line is between the two.
func continuesList(raw, last string, blank bool) bool {
	if !strings.HasPrefix(last, "* ") || strings.HasPrefix(raw, "#") {
		return false
	}

	return !blank || strings.HasPrefix(raw, "* ") || strings.HasPrefix(raw, "- ") || strings.HasPrefix(raw, "+ ") ||
		strings.HasPrefix(raw, " ") || strings.HasPrefix(raw, "\t")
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
