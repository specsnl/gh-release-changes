package github_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"reflect"
	"regexp"
	"strconv"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/releasechanges"
)

// fakeNumbers answers the issueOrPullRequest query the way GitHub does: one
// aliased field per number, null with a typed and pathed error for a number it
// has no answer for.
type fakeNumbers struct {
	t *testing.T

	// types maps a number to its __typename; one that is not in it does not
	// exist.
	types map[int]string

	// refused maps a number to the type of error it is refused with; "" is a
	// null without an error.
	refused map[int]string

	// repoError, when set, is the type of an error on the repository itself.
	repoError string

	// unpathedError adds an error that names no field.
	unpathedError bool

	status int

	queries   []string
	variables []map[string]any
}

var numberAliasRe = regexp.MustCompile(`(n\d+): issueOrPullRequest\(number: (\d+)\) \{ __typename \}`)

func (f *fakeNumbers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if f.status != 0 {
		reply(w, f.status, nil, `{"message":"refused"}`)

		return
	}

	var request struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}

	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		f.t.Errorf("decode the GraphQL request: %v", err)
	}

	f.queries = append(f.queries, request.Query)
	f.variables = append(f.variables, request.Variables)

	nodes := map[string]any{}
	data := map[string]any{"repository": nodes}

	var errs []map[string]any

	for _, m := range numberAliasRe.FindAllStringSubmatch(request.Query, -1) {
		n, _ := strconv.Atoi(m[2])

		if typename, ok := f.types[n]; ok {
			nodes[m[1]] = map[string]any{"__typename": typename}

			continue
		}

		nodes[m[1]] = nil

		kind, refused := f.refused[n]

		switch {
		case !refused:
			errs = append(errs, map[string]any{
				"type": "NOT_FOUND", "path": []any{"repository", m[1]},
				"message": fmt.Sprintf("Could not resolve to an issue or pull request with the number of %d.", n),
			})
		case kind != "":
			errs = append(errs, map[string]any{
				"type": kind, "path": []any{"repository", m[1]}, "message": "Resource not accessible by integration",
			})
		}
	}

	if f.repoError != "" {
		data["repository"] = nil
		errs = []map[string]any{{"type": f.repoError, "path": []any{"repository"}, "message": "No repository for you"}}
	}

	if f.unpathedError {
		errs = append(errs, map[string]any{"message": "Something went wrong"})
	}

	response := map[string]any{"data": data}
	if len(errs) > 0 {
		response["errors"] = errs
	}

	body, _ := json.Marshal(response)
	reply(w, http.StatusOK, nil, string(body))
}

func TestCheckIssues(t *testing.T) {
	fake := &fakeNumbers{
		t:       t,
		types:   map[int]string{57: "Issue", 58: "PullRequest", 60: "Issue"},
		refused: map[int]string{61: "FORBIDDEN", 62: ""},
	}

	got, err := newClientFor(t, fake, "example-org/app").CheckIssues(context.Background(), []int{57, 58, 59, 60, 61, 62})
	if err != nil {
		t.Fatalf("CheckIssues: %v", err)
	}

	if want := []int{57, 60}; !reflect.DeepEqual(got.Issues, want) {
		t.Errorf("issues = %v, want %v", got.Issues, want)
	}

	// The pull request #58 and the missing #59 are neither.
	want := map[int]string{61: "Resource not accessible by integration", 62: "not returned by GitHub"}
	if !reflect.DeepEqual(got.Unreadable, want) {
		t.Errorf("unreadable = %v, want %v", got.Unreadable, want)
	}

	if len(fake.queries) != 1 {
		t.Fatalf("made %d queries, want 1", len(fake.queries))
	}

	if want := map[string]any{"owner": "example-org", "name": "app"}; !reflect.DeepEqual(fake.variables[0], want) {
		t.Errorf("variables = %v, want %v", fake.variables[0], want)
	}
}

func TestCheckIssues_Batches(t *testing.T) {
	fake := &fakeNumbers{t: t, types: map[int]string{}}

	var numbers []int
	for n := 1; n <= 150; n++ {
		numbers = append(numbers, n)
		fake.types[n] = "Issue"
	}

	got, err := newClientFor(t, fake, "example-org/app").CheckIssues(context.Background(), numbers)
	if err != nil {
		t.Fatalf("CheckIssues: %v", err)
	}

	if len(fake.queries) != 2 {
		t.Errorf("made %d queries, want 2 for 150 numbers", len(fake.queries))
	}

	if !reflect.DeepEqual(got.Issues, numbers) {
		t.Errorf("issues = %v, want all 150", got.Issues)
	}
}

func TestCheckIssues_NothingToCheck(t *testing.T) {
	fake := &fakeNumbers{t: t}

	got, err := newClientFor(t, fake, "example-org/app").CheckIssues(context.Background(), nil)
	if err != nil || len(got.Issues) != 0 || len(got.Unreadable) != 0 {
		t.Fatalf("CheckIssues = %+v, %v; want nothing", got, err)
	}

	if len(fake.queries) != 0 {
		t.Errorf("made %d queries, want none", len(fake.queries))
	}
}

// A repository the token may read nothing of leaves every number unanswered.
func TestCheckIssues_RefusedRepository(t *testing.T) {
	fake := &fakeNumbers{t: t, repoError: "FORBIDDEN"}

	got, err := newClientFor(t, fake, "example-org/app").CheckIssues(context.Background(), []int{57, 58})
	if err != nil {
		t.Fatalf("CheckIssues: %v", err)
	}

	want := map[int]string{57: "No repository for you", 58: "No repository for you"}
	if !reflect.DeepEqual(got.Unreadable, want) {
		t.Errorf("unreadable = %v, want %v", got.Unreadable, want)
	}
}

func TestCheckIssues_Failures(t *testing.T) {
	for _, tc := range []struct {
		name string
		fake fakeNumbers
		want error
		text string
	}{
		{"forbidden", fakeNumbers{status: http.StatusForbidden}, releasechanges.ErrForbidden, "Issues: read"},
		{"server error", fakeNumbers{status: http.StatusBadGateway}, nil, ""},
		{"an error without a path", fakeNumbers{unpathedError: true}, nil, ""},
		{"a missing repository", fakeNumbers{repoError: "NOT_FOUND"}, releasechanges.ErrRepoNotFound, "example-org/app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := tc.fake
			fake.t = t

			_, err := newClientFor(t, &fake, "example-org/app").CheckIssues(context.Background(), []int{57})
			if err == nil {
				t.Fatal("CheckIssues succeeded, want an error")
			}

			if tc.want != nil && (!errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.text)) {
				t.Errorf("error = %v, want %v naming %q", err, tc.want, tc.text)
			}

			if tc.want == nil && releasechanges.KindOf(err) != "" {
				t.Errorf("error = %v, want it unmapped", err)
			}
		})
	}
}
