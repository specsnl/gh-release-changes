package changes_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/changes"
)

func TestLinkClosing(t *testing.T) {
	for _, tc := range []struct {
		name    string
		title   string
		closing []int
		issues  []int
		sources changes.IssueSources
	}{
		{
			name:    "closes nothing",
			title:   "fix(12): x",
			issues:  []int{12},
			sources: changes.IssueSources{Title: []int{12}, Closing: []int{}},
		},
		{
			name:    "closes what the title scopes",
			title:   "fix(12): x",
			closing: []int{12},
			issues:  []int{12},
			sources: changes.IssueSources{Title: []int{12}, Closing: []int{12}},
		},
		{
			name:    "closes a second issue, added after the title's",
			title:   "fix(12): x",
			closing: []int{13, 12},
			issues:  []int{12, 13},
			sources: changes.IssueSources{Title: []int{12}, Closing: []int{12, 13}},
		},
		{
			name:    "the title's order is kept, the closing issues are ascending and deduplicated",
			title:   "fix(30,20): x",
			closing: []int{9, 5, 9},
			issues:  []int{30, 20, 5, 9},
			sources: changes.IssueSources{Title: []int{30, 20}, Closing: []int{5, 9}},
		},
		{
			name:    "a title without a scope",
			title:   "docs: update the changelog",
			closing: []int{8},
			issues:  []int{8},
			sources: changes.IssueSources{Title: []int{}, Closing: []int{8}},
		},
		{
			name:    "an unchecked reference in the title is not the title's",
			title:   "fixer-improvement (#12)",
			closing: []int{8},
			issues:  []int{8},
			sources: changes.IssueSources{Title: []int{}, Closing: []int{8}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := changes.Parse("* " + tc.title + " by @octocat in https://github.com/o/r/pull/1\n")
			group := items[0].Group

			changes.LinkClosing(items, map[int][]int{1: tc.closing, 2: {99}})

			item := items[0]
			if !reflect.DeepEqual(item.Issues, tc.issues) {
				t.Errorf("issues = %v, want %v", item.Issues, tc.issues)
			}

			if item.IssueSources == nil || !reflect.DeepEqual(*item.IssueSources, tc.sources) {
				t.Errorf("issue sources = %+v, want %+v", item.IssueSources, tc.sources)
			}

			if item.Group != group {
				t.Errorf("group = %q, want it unchanged from %q", item.Group, group)
			}
		})
	}
}

func TestCandidates(t *testing.T) {
	for _, tc := range []struct {
		title string
		want  []int
	}{
		{"fix: keep the filter (GH-57)", []int{57}},
		{"fix: keep the filter #57", []int{57}},
		{"fix: keep the filter (gh-57)", []int{57}},
		{"Gh-57: add an export", []int{57}},
		{"#57: add an export", []int{57}},
		{"[#57] add an export", []int{57}},
		{"fix: a pair (#12/#13)", []int{12, 13}},
		{"fix: a range #14-#15, GH-16-GH-17", []int{14, 15, 16, 17}},
		{"Closes #13, #12 and #13", []int{12, 13}},
		{`Revert "feat(#57): add the export"`, []int{57}},
		{"feature(#57): not a type", []int{57}},
		{"fix(GH-57): not an issue scope", []int{57}},
		{"fix(api #57): not an issue scope", []int{57}},

		{"fix(57): a scope needs no check", nil},
		{"fix(#57): a scope needs no check, and neither does repeating it (#57)", nil},
		{"fix: no reference to 57", nil},
		{"fix: zero is a placeholder (#0, #000, GH-000)", nil},
		{"fix: longer than any number #99999999999999999999", nil},

		// What GitHub would not link either, or links to another repository.
		{"fix: bump the action to v2#3", nil},
		{"fix: the docs/page#3 link", nil},
		{"fix: HIGH-3 and high-3", nil},
		{"fix: it&#39;s", nil},
		{"fix: #57abc", nil},
		{"fix: follow-up to owner/repo#57", nil},
		{"fix: see https://github.com/owner/repo/issues/57", nil},
		{"fix: see https://example.com/?ref=#57 and https://example.com/?q=GH-57", nil},
	} {
		t.Run(tc.title, func(t *testing.T) {
			items := changes.Parse(line(tc.title, "octocat", "1"))
			if len(items) != 1 {
				t.Fatalf("Parse returned %d items, want 1", len(items))
			}

			if got := changes.Candidates(items); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("candidates = %v, want %v", got, tc.want)
			}
		})
	}
}

// The notes already say that these numbers are pull requests.
func TestCandidates_NoPullRequestOfTheRelease(t *testing.T) {
	items := changes.Parse(line("feat: add x", "octocat", "70") + "\n" +
		line(`Revert "feat: add x (#70)"`, "octocat", "71") + "\n" +
		line("fix: its own number, and another (#72, #57)", "octocat", "72"))

	if got, want := changes.Candidates(items), []int{57}; !reflect.DeepEqual(got, want) {
		t.Errorf("candidates = %v, want %v", got, want)
	}
}

func TestLinkCandidates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		title  string
		issues []int
		want   []int
	}{
		{"an issue", "fix: x (#57)", []int{57}, []int{57}},
		{"a pull request, or nothing", "fix: x (#57)", nil, []int{}},
		{"after the scopes, in title order", "fix(90): x (#80, GH-70, #60)", []int{60, 70, 80}, []int{90, 80, 70, 60}},
		{"only those of its own title", "fix: x (#57)", []int{57, 58}, []int{57}},
		{"an unclassified title", "#57: add an export", []int{57}, []int{57}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := changes.Parse(line(tc.title, "octocat", "1"))
			group := items[0].Group

			changes.LinkCandidates(items, tc.issues)

			if got := items[0]; !reflect.DeepEqual(got.Issues, tc.want) || got.Group != group || got.IssueSources != nil {
				t.Errorf("item = %+v, want issues %v, group %s and no issue sources", got, tc.want, group)
			}
		})
	}
}

// The issues the check confirmed are the title's, before the closing ones, and
// one that is both is listed once.
func TestLinkCandidates_BeforeLinkClosing(t *testing.T) {
	items := changes.Parse(line("fix(90): x (#80)", "octocat", "1"))

	changes.LinkCandidates(items, []int{80})
	changes.LinkClosing(items, map[int][]int{1: {80, 7}})

	if want := []int{90, 80, 7}; !reflect.DeepEqual(items[0].Issues, want) {
		t.Errorf("issues = %v, want %v", items[0].Issues, want)
	}

	want := changes.IssueSources{Title: []int{90, 80}, Closing: []int{7, 80}}
	if got := *items[0].IssueSources; !reflect.DeepEqual(got, want) {
		t.Errorf("issue sources = %+v, want %+v", got, want)
	}
}

func TestLinkCandidates_SortsAgain(t *testing.T) {
	items := changes.Parse(line("fix: none", "octocat", "1") + "\n" + line("fix: x (#7)", "octocat", "2"))

	changes.LinkCandidates(items, []int{7})

	if items[0].PR != 2 {
		t.Errorf("first item = #%d, want #2, which has an issue now", items[0].PR)
	}
}

// An item that now references an issue moves above the items without one.
func TestLinkClosing_SortsAgain(t *testing.T) {
	items := changes.Parse(strings.Join([]string{
		"* fix: no issue by @octocat in https://github.com/o/r/pull/1",
		"* fix(50): issue 50 by @octocat in https://github.com/o/r/pull/2",
		"* fix: closes 7 by @octocat in https://github.com/o/r/pull/3",
	}, "\n"))

	changes.LinkClosing(items, map[int][]int{3: {7}})

	var prs []int
	for _, item := range items {
		prs = append(prs, item.PR)
	}

	if want := []int{3, 2, 1}; !reflect.DeepEqual(prs, want) {
		t.Errorf("order = %v, want %v", prs, want)
	}
}

// The JSON lists both sources, also when empty; without linking the field is
// left out, so the document is unchanged.
func TestIssueSources_JSON(t *testing.T) {
	items := changes.Parse("* fix(12): x by @octocat in https://github.com/o/r/pull/1\n")

	plain, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(plain), "issue_sources") {
		t.Errorf("an unlinked item has issue_sources: %s", plain)
	}

	changes.LinkClosing(items, nil)

	linked, err := json.Marshal(items[0])
	if err != nil {
		t.Fatal(err)
	}

	if want := `"issue_sources":{"title":[12],"closing":[]}`; !strings.Contains(string(linked), want) {
		t.Errorf("linked item = %s, want it to contain %s", linked, want)
	}
}
