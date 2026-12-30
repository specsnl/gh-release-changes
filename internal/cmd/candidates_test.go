package cmd_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/cmd"
	"github.com/specsnl/gh-release-changes/internal/github"
	"github.com/specsnl/gh-release-changes/internal/util/exit"
)

// fakeCandidates is a CandidateSource that answers from memory and records
// every request.
type fakeCandidates struct {
	issues     []int
	unreadable map[int]string
	err        error

	requests [][]int
}

func (f *fakeCandidates) CheckIssues(_ context.Context, numbers []int) (changes.IssueCheck, error) {
	f.requests = append(f.requests, numbers)

	if f.err != nil {
		return changes.IssueCheck{}, f.err
	}

	check := changes.IssueCheck{Unreadable: only(f.unreadable, numbers)}

	for _, n := range numbers {
		if slices.Contains(f.issues, n) {
			check.Issues = append(check.Issues, n)
		}
	}

	return check, nil
}

// candidateBody references issues in every way a title can: #57 and #58 are
// issues and #40 is a pull request.
const candidateBody = "" +
	"* fix: keep the filter (GH-57) by @alice in https://github.com/o/app/pull/70\n" +
	"* fix: follow-up to #40 by @alice in https://github.com/o/app/pull/71\n" +
	"* #58: add an export by @alice in https://github.com/o/app/pull/72\n"

// withCandidates makes check the CandidateSource of app.
func withCandidates(app *cmd.App, check *fakeCandidates) *cmd.App {
	app.NewCandidateSource = func(string) (cmd.CandidateSource, error) { return check, nil }

	return app
}

// candidateApp returns an App over candidateBody in o/app.
func candidateApp(check *fakeCandidates) *cmd.App {
	return withCandidates(appWith(&fakeNotes{notes: github.Notes{Body: candidateBody}}), check)
}

func TestCandidates_Issues(t *testing.T) {
	check := &fakeCandidates{issues: []int{57, 58}}

	_, stdout, _, err := runApp(t, candidateApp(check), nil, "-R", "o/app", "issues", "v2", "--unlinked")
	if err != nil {
		t.Fatalf("issues: %v", err)
	}

	want := "## Issues\n\n### Bug fixes\n\n* #57\n\n### Unclassified\n\n* #58\n\n" +
		"### Pull requests without an issue\n\n* #71 fix: follow-up to #40\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}

	if want := [][]int{{40, 57, 58}}; !reflect.DeepEqual(check.requests, want) {
		t.Errorf("requests = %v, want %v", check.requests, want)
	}
}

func TestCandidates_Items(t *testing.T) {
	_, stdout, _, err := runApp(t, candidateApp(&fakeCandidates{issues: []int{57, 58}}), nil, "-R", "o/app", "items", "v2")
	if err != nil {
		t.Fatalf("items: %v", err)
	}

	for _, want := range []string{"\"issues\": [\n        57\n      ]", "\"issues\": [\n        58\n      ]", `"issues": []`} {
		if strings.Count(stdout, want) != 1 {
			t.Errorf("the items have %q %d times, want once:\n%s", want, strings.Count(stdout, want), stdout)
		}
	}

	if strings.Contains(stdout, "issue_sources") {
		t.Error("issue_sources is in the output without --link")
	}
}

// The verified issues are the title's, so --link closing does not repeat them.
func TestCandidates_WithLinkClosing(t *testing.T) {
	app := linkApp(&fakeNotes{notes: github.Notes{Body: candidateBody}}, &fakeClosing{closing: map[int][]int{70: {57, 90}}})

	_, stdout, _, err := runApp(t, withCandidates(app, &fakeCandidates{issues: []int{57}}), nil,
		"-R", "o/app", "--link", "closing", "items", "v2")
	if err != nil {
		t.Fatalf("items: %v", err)
	}

	compact := strings.Join(strings.Fields(stdout), "")
	for _, want := range []string{`"issues":[57,90]`, `"issue_sources":{"title":[57],"closing":[57,90]}`} {
		if !strings.Contains(compact, want) {
			t.Errorf("the items do not contain %s:\n%s", want, stdout)
		}
	}
}

// A verified issue moves its pull request up in the list.
func TestCandidates_Sort(t *testing.T) {
	body := "* fix: one by @alice in https://github.com/o/app/pull/70\n* fix: two (#57) by @alice in https://github.com/o/app/pull/71\n"
	app := withCandidates(appWith(&fakeNotes{notes: github.Notes{Body: body}}), &fakeCandidates{issues: []int{57}})

	_, stdout, _, err := runApp(t, app, nil, "-R", "o/app", "sort", "v2")
	if err != nil {
		t.Fatalf("sort: %v", err)
	}

	if one, two := strings.Index(stdout, "fix: one"), strings.Index(stdout, "fix: two"); one < 0 || two < 0 || two > one {
		t.Errorf("the pull request with an issue is not first:\n%s", stdout)
	}
}

func TestCandidates_Dump(t *testing.T) {
	details := &fakeDetails{}
	app := candidateApp(&fakeCandidates{issues: []int{57, 58}})
	app.NewDetailsSource = func(string) (cmd.DetailsSource, error) { return details, nil }

	if _, _, _, err := runApp(t, app, nil, "-R", "o/app", "dump", "v2"); err != nil && exit.Of(err) != exit.Skipped {
		t.Fatalf("dump: %v", err)
	}

	if len(details.requests) == 0 || !reflect.DeepEqual(details.requests[0].issues, []int{57, 58}) {
		t.Errorf("requests = %+v, want the details of #57 and #58", details.requests)
	}
}

// dump could read every issue it describes, so the exit code is the check's.
func TestCandidates_UnreadableInDump(t *testing.T) {
	app := candidateApp(&fakeCandidates{unreadable: map[int]string{58: "no access"}})
	app.NewDetailsSource = func(string) (cmd.DetailsSource, error) {
		pullRequests := map[int]changes.PullRequest{70: {Number: 70}, 71: {Number: 71}, 72: {Number: 72}}

		return &fakeDetails{details: changes.Details{PullRequests: pullRequests}}, nil
	}

	_, stdout, stderr, err := runApp(t, app, nil, "-R", "o/app", "dump", "v2")
	if code := exit.Of(err); code != exit.Skipped {
		t.Errorf("exit code = %s, want %s (error: %v)", code, exit.Skipped, err)
	}

	if stdout == "" || strings.Count(stderr, "could not be") != 1 || !strings.Contains(stderr, "warning: #58 in a title") {
		t.Errorf("stdout, stderr = %q, %q; want the dump, and one warning, about #58", stdout, stderr)
	}
}

func TestCandidates_CheckNotes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		notes string
		check *fakeCandidates
		code  exit.Code
	}{
		{"covered", "#57 and #58", &fakeCandidates{issues: []int{57, 58}}, exit.OK},
		{"missing", "#57", &fakeCandidates{issues: []int{57, 58}}, exit.Mismatch},
		{"unreadable", "#57", &fakeCandidates{issues: []int{57}, unreadable: map[int]string{58: "no access"}}, exit.Skipped},
		{
			"missing and unreadable", "nothing",
			&fakeCandidates{issues: []int{57}, unreadable: map[int]string{58: "no access"}}, exit.Mismatch | exit.Skipped,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := runWithStdin(t, candidateApp(tc.check), tc.notes, "-R", "o/app", "check-notes", "v2", "--file", "-")
			if code := exit.Of(err); code != tc.code {
				t.Errorf("exit code = %s, want %s (error: %v)", code, tc.code, err)
			}
		})
	}
}

func TestCandidates_Ticket(t *testing.T) {
	app, fakes := ticketApp(t)
	fakes.notes.notes.Body = candidateBody

	_, stdout, _, err := runApp(t, withCandidates(app, &fakeCandidates{issues: []int{57}, unreadable: map[int]string{58: "no access"}}), nil,
		"-R", "o/app", "ticket", "v2.0.0", "--dry-run")
	if code := exit.Of(err); code != exit.Skipped {
		t.Errorf("exit code = %s, want %s (error: %v)", code, exit.Skipped, err)
	}

	if !strings.Contains(stdout, "* #57\n") {
		t.Errorf("the ticket does not list #57:\n%s", stdout)
	}
}

// #N and GH-N are in the source repository, so they are no issues of another
// --scope-issue-repo, and there is nothing to ask. The comparison ignores case.
func TestCandidates_ScopeIssueRepo(t *testing.T) {
	for _, tc := range []struct {
		repo     string
		requests int
		want     string
	}{
		{"o/tracker", 0, "* o/tracker#12\n"},
		{"O/App", 1, "* #12\n* #57\n"},
	} {
		t.Run(tc.repo, func(t *testing.T) {
			check := &fakeCandidates{issues: []int{57}}
			notes := &fakeNotes{notes: github.Notes{Body: "* fix(#12): x (#57) by @alice in https://github.com/o/app/pull/70\n"}}

			_, stdout, stderr, err := runApp(t, withCandidates(appWith(notes), check), nil,
				"-R", "o/app", "--debug", "issues", "v2", "--scope-issue-repo", tc.repo)
			if err != nil {
				t.Fatalf("issues: %v", err)
			}

			if want := "## Issues\n\n### Bug fixes\n\n" + tc.want; stdout != want {
				t.Errorf("stdout = %q, want %q", stdout, want)
			}

			if len(check.requests) != tc.requests {
				t.Errorf("made %d requests, want %d", len(check.requests), tc.requests)
			}

			if logged := strings.Contains(stderr, "outside the issue repository left out"); logged != (tc.requests == 0) {
				t.Errorf("stderr = %q, want the references that are left out logged: %t", stderr, tc.requests == 0)
			}
		})
	}
}

// Without a candidate GitHub is not asked, and no client is made for it.
func TestCandidates_None(t *testing.T) {
	app := appWith(fixtureNotes(t, "final"))
	app.NewCandidateSource = func(string) (cmd.CandidateSource, error) {
		t.Error("a CandidateSource was created for a release without candidates")

		return &fakeCandidates{}, nil
	}

	if _, _, _, err := runApp(t, app, nil, "items", "v2.0.0"); err != nil {
		t.Fatalf("items: %v", err)
	}
}

// A reference that could not be checked is left out with a warning, and every
// command still prints its product and exits 4.
func TestCandidates_Unreadable(t *testing.T) {
	const warning = "warning: #58 in a title could not be checked and is left out: Resource not accessible by integration\n"

	for _, command := range []string{"items", "sort", "issues"} {
		t.Run(command, func(t *testing.T) {
			check := &fakeCandidates{issues: []int{57}, unreadable: map[int]string{58: "Resource not accessible by integration"}}

			_, stdout, stderr, err := runApp(t, candidateApp(check), nil, "-R", "o/app", command, "v2")
			if code := exit.Of(err); code != exit.Skipped {
				t.Errorf("exit code = %s, want %s (error: %v)", code, exit.Skipped, err)
			}

			if !strings.Contains(stdout, "57") {
				t.Errorf("the product is missing:\n%s", stdout)
			}

			if strings.Count(stderr, warning) != 1 || strings.Contains(stderr, "#40") {
				t.Errorf("stderr = %q, want one warning, about #58", stderr)
			}
		})
	}
}

func TestCandidates_UnreadableInDescribe(t *testing.T) {
	app, release, _ := describeApp(t, "")
	app.NewNotesSource = func(string) (cmd.NotesSource, error) {
		return &fakeNotes{notes: github.Notes{Body: candidateBody}}, nil
	}

	_, stdout, _, err := runApp(t, withCandidates(app, &fakeCandidates{unreadable: map[int]string{58: "no access"}}), nil,
		"describe", "v2.0.0", "--yes")
	if code := exit.Of(err); code != exit.Skipped {
		t.Errorf("exit code = %s, want %s (error: %v)", code, exit.Skipped, err)
	}

	if release.written == nil || stdout != releaseURL+"\n" {
		t.Errorf("written = %v, stdout = %q; want the description written and its URL", release.written, stdout)
	}
}

func TestCandidates_Failure(t *testing.T) {
	_, stdout, _, err := runApp(t, candidateApp(&fakeCandidates{err: errors.New("bad gateway")}), nil, "-R", "o/app", "issues", "v2")
	if code := exit.Of(err); code != exit.Error {
		t.Errorf("exit code = %s, want %s (error: %v)", code, exit.Error, err)
	}

	if stdout != "" {
		t.Errorf("a failed run produced a product: %q", stdout)
	}
}

func TestHint_NoIssues(t *testing.T) {
	const (
		fixes = "* fix: x by @alice in https://github.com/o/app/pull/3\n* chore: y by @alice in https://github.com/o/app/pull/4\n"
		deps  = "* build(deps): bump z by @dependabot[bot] in https://github.com/o/app/pull/5\n"
	)

	for _, tc := range []struct {
		name string
		body string
		args []string
		want string
	}{
		{
			"no issue", fixes + deps, nil,
			"info: no issue found for 2 pull requests; --link closing also finds the issues they close on GitHub, " +
				"--unlinked lists the pull requests themselves\n",
		},
		{
			"with --unlinked", fixes, []string{"--unlinked"},
			"info: no issue found for 2 pull requests; --link closing also finds the issues they close on GitHub\n",
		},
		{
			"with --link closing", fixes, []string{"--link", "closing"},
			"info: no issue found for 2 pull requests; --unlinked lists the pull requests themselves\n",
		},
		{
			"with both, one pull request", "* fix: x by @alice in https://github.com/o/app/pull/3\n",
			[]string{"--unlinked", "--link", "closing"}, "info: no issue found for 1 pull request\n",
		},
		{"only dependency updates", deps, nil, ""},
		{"no pull requests", "", nil, ""},
		{"an issue", fixes + "* fix(12): z by @alice in https://github.com/o/app/pull/6\n", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := linkApp(&fakeNotes{notes: github.Notes{Body: tc.body}}, &fakeClosing{})

			_, stdout, stderr, err := runApp(t, app, nil, append([]string{"-R", "o/app", "issues", "v2"}, tc.args...)...)
			if err != nil {
				t.Fatalf("issues: %v", err)
			}

			if stderr != tc.want {
				t.Errorf("stderr = %q, want %q", stderr, tc.want)
			}

			if tc.want != "" && !strings.Contains(stdout, "No issues.") {
				t.Errorf("stdout = %q, want the empty list as before", stdout)
			}
		})
	}
}

// ticket lists the pull requests without an issue by default, so its hint only
// names --link closing.
func TestHint_Ticket(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"--unlinked=false"}, true},
	} {
		t.Run(fmt.Sprint(tc.args), func(t *testing.T) {
			app, fakes := ticketApp(t)
			fakes.notes.notes.Body = "* fix: x by @alice in https://github.com/o/app/pull/3\n"

			_, _, stderr, err := runApp(t, app, nil, append([]string{"-R", "o/app", "ticket", "v2.0.0", "--dry-run"}, tc.args...)...)
			if err != nil {
				t.Fatalf("ticket: %v", err)
			}

			if !strings.Contains(stderr, "info: no issue found for 1 pull request; --link closing") {
				t.Errorf("stderr = %q, want the hint", stderr)
			}

			if got := strings.Contains(stderr, "--unlinked"); got != tc.want {
				t.Errorf("the hint names --unlinked: %t, want %t", got, tc.want)
			}
		})
	}
}
