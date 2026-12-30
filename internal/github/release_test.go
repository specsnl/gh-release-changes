package github_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/specsnl/gh-release-changes/internal/releasechanges"
)

func releaseJSON(id int, tag string, draft bool) string {
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"body":"text","draft":%t,"target_commitish":"release/3","html_url":"https://github.com/example-org/app/releases/%d"}`, id, tag, draft, id)
}

func TestRelease_Published(t *testing.T) {
	client := newClientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/repos/example-org/app/releases/tags/release%2F1.0" {
			t.Errorf("unexpected request: %s", r.URL.EscapedPath())
		}

		reply(w, http.StatusOK, nil, releaseJSON(7, "release/1.0", false))
	}), "example-org/app")

	got, err := client.Release(context.Background(), "release/1.0")
	if err != nil {
		t.Fatalf("Release: %v", err)
	}

	if got.ID != 7 || got.Tag != "release/1.0" || got.Body != "text" || got.URL != "https://github.com/example-org/app/releases/7" || got.Draft {
		t.Errorf("release = %+v", got)
	}
}

// A draft is not found by its tag, only in the list, which is read to the end.
func TestRelease_Draft(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/releases/tags/"), strings.HasSuffix(r.URL.Path, "/git/ref/tags/v5"):
			reply(w, http.StatusNotFound, nil, `{"message":"Not Found"}`)
		case strings.Contains(r.URL.Path, "/git/ref/tags/"), r.URL.Path == "/repos/example-org/app":
			reply(w, http.StatusOK, nil, `{}`)
		case r.URL.Query().Get("page") == "1":
			full := make([]string, 100)
			for i := range full {
				full[i] = releaseJSON(i+100, fmt.Sprintf("v0.%d", i), false)
			}

			reply(w, http.StatusOK, nil, "["+strings.Join(full, ",")+"]")
		default:
			reply(w, http.StatusOK, nil, "["+releaseJSON(8, "v4", false)+","+releaseJSON(9, "v3", true)+"]")
		}
	})

	got, err := newClientFor(t, handler, "example-org/app").Release(context.Background(), "v3")
	if err != nil {
		t.Fatalf("Release: %v", err)
	}

	if got.ID != 9 || !got.Draft || got.Target != "release/3" {
		t.Errorf("release = %+v, want the draft", got)
	}

	_, err = newClientFor(t, handler, "example-org/app").Release(context.Background(), "v4")
	if !errors.Is(err, releasechanges.ErrReleaseNotFound) || !strings.Contains(err.Error(), "v4") {
		t.Errorf("error = %v, want ErrReleaseNotFound naming the tag", err)
	}

	_, err = newClientFor(t, handler, "example-org/app").Release(context.Background(), "v5")
	if !errors.Is(err, releasechanges.ErrTagNotFound) || !strings.Contains(err.Error(), "v5") {
		t.Errorf("error = %v, want ErrTagNotFound naming the tag", err)
	}
}

func TestRelease_Failures(t *testing.T) {
	forbidden := func(w http.ResponseWriter) { reply(w, http.StatusForbidden, nil, `{"message":"no"}`) }
	missing := func(w http.ResponseWriter) { reply(w, http.StatusNotFound, nil, `{"message":"Not Found"}`) }

	for _, tc := range []struct {
		name        string
		byTag, list func(http.ResponseWriter)
		want        error
		text        string
	}{
		{"forbidden", forbidden, nil, releasechanges.ErrForbidden, "Contents: read"},
		{"the list forbidden", missing, forbidden, releasechanges.ErrForbidden, "Contents: read"},
		{"no repository", missing, missing, releasechanges.ErrRepoNotFound, "example-org/app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/releases/tags/") {
					tc.byTag(w)
				} else {
					tc.list(w)
				}
			}), "example-org/app")

			_, err := client.Release(context.Background(), "v2")
			if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error = %v, want %v naming %q", err, tc.want, tc.text)
			}
		})
	}
}

// Only the body is sent, so the title and the draft, pre-release and latest
// state stay as they are.
func TestUpdateReleaseBody(t *testing.T) {
	var request map[string]any

	client := newClientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/repos/example-org/app/releases/7" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}

		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &request); err != nil {
			t.Errorf("decode the request: %v", err)
		}

		reply(w, http.StatusOK, nil, releaseJSON(7, "v2", false))
	}), "example-org/app")

	got, err := client.UpdateReleaseBody(context.Background(), 7, "new")
	if err != nil {
		t.Fatalf("UpdateReleaseBody: %v", err)
	}

	if len(request) != 1 || request["body"] != "new" {
		t.Errorf("request = %v, want only the body", request)
	}

	if got.URL != "https://github.com/example-org/app/releases/7" {
		t.Errorf("URL = %q", got.URL)
	}
}

// GitHub refuses an edit with a 403, or with a 404 when the token lacks the
// workflow permission.
func TestUpdateReleaseBody_Forbidden(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusNotFound} {
		client := newClientFor(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			reply(w, status, nil, `{"message":"no"}`)
		}), "example-org/app")

		_, err := client.UpdateReleaseBody(context.Background(), 7, "new")
		if !errors.Is(err, releasechanges.ErrForbidden) || !strings.Contains(err.Error(), "workflow permission") {
			t.Errorf("%d: error = %v, want ErrForbidden naming the permissions", status, err)
		}
	}
}
