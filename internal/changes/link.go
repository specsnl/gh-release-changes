package changes

import "slices"

// IssueCheck is what GitHub says about the [Candidates] of a release. A number
// in neither field is a pull request, or does not exist.
type IssueCheck struct {
	// Issues are the numbers that are issues.
	Issues []int

	// Unreadable are the numbers GitHub does not say it about, with its reason.
	Unreadable map[int]string
}

// Candidates returns the numbers the titles of items name outside their issue
// scopes, ascending and deduplicated: the ones to look up before
// [LinkCandidates]. A pull request of the release itself is left out, as that
// number is no issue.
func Candidates(items []Item) []int {
	var candidates []int

	for _, item := range items {
		for _, n := range item.candidates {
			if !hasPR(items, n) {
				candidates = append(candidates, n)
			}
		}
	}

	slices.Sort(candidates)

	return slices.Compact(candidates)
}

// LinkCandidates adds to every item the [Candidates] of its own title that are
// in issues, after the issues of its scopes and in title order. It goes before
// [LinkClosing], which takes the issues an item has by then as its title's.
//
// The items are sorted again, as in [LinkClosing].
func LinkCandidates(items []Item, issues []int) {
	for i := range items {
		item := &items[i]

		for _, n := range item.candidates {
			if slices.Contains(issues, n) && !slices.Contains(item.Issues, n) {
				item.Issues = append(item.Issues, n)
			}
		}
	}

	Sort(items)
}

// LinkClosing adds to every item the issues its pull request closes on GitHub
// — closing maps a PR number to those issue numbers — after the issues of its
// title, and records both sources in IssueSources. Every item gets
// IssueSources, also one closing nothing.
//
// The items are sorted again: an item that referenced no issue may now, and
// the order is by first issue.
func LinkClosing(items []Item, closing map[int][]int) {
	for i := range items {
		item := &items[i]

		closes := append([]int{}, closing[item.PR]...)
		slices.Sort(closes)
		closes = slices.Compact(closes)

		item.IssueSources = &IssueSources{Title: append([]int{}, item.Issues...), Closing: closes}

		for _, n := range closes {
			if !slices.Contains(item.Issues, n) {
				item.Issues = append(item.Issues, n)
			}
		}
	}

	Sort(items)
}
