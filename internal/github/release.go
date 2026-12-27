package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/specsnl/gh-release-changes/internal/releasechanges"
)

// needsReleaseWrite is why writing a release is refused. GitHub answers with a
// 404 as well as a 403: for a token that can read releases but not edit them,
// and for one without the workflow permission when the release's commit has
// other workflow files than the default branch.
const needsReleaseWrite = "editing the release needs Contents: write access to the repository, " +
	"and the workflow permission when its commit has other workflow files than the default branch"

// releasesPage is the most releases GitHub returns in one page.
const releasesPage = 100

// Release is a GitHub release, published or draft.
type Release struct {
	ID    int64
	Tag   string
	Body  string
	URL   string
	Draft bool
}

type releaseResponse struct {
	ID      int64  `json:"id"`
	TagName string `json:"tag_name"`
	Body    string `json:"body"`
	HTMLURL string `json:"html_url"`
	Draft   bool   `json:"draft"`
}

func (r releaseResponse) release() Release {
	return Release{ID: r.ID, Tag: r.TagName, Body: r.Body, URL: r.HTMLURL, Draft: r.Draft}
}

// Release returns the release of tag, or ErrReleaseNotFound. GitHub's lookup by
// tag only knows published releases, so a draft is looked up in the list.
func (c *Client) Release(ctx context.Context, tag string) (Release, error) {
	var response releaseResponse

	err := c.rest.DoWithContext(ctx, http.MethodGet, c.repoPath()+"/releases/tags/"+url.PathEscape(tag), nil, &response)
	if err == nil {
		return response.release(), nil
	}

	if statusOf(err) != http.StatusNotFound {
		return Release{}, c.mapError(err, releasechanges.ErrReleaseNotFound, tag)
	}

	for page := 1; ; page++ {
		query := url.Values{"per_page": {strconv.Itoa(releasesPage)}, "page": {strconv.Itoa(page)}}

		var releases []releaseResponse

		err := c.rest.DoWithContext(ctx, http.MethodGet, c.repoPath()+"/releases?"+query.Encode(), nil, &releases)
		if err != nil {
			return Release{}, c.mapError(err, releasechanges.ErrRepoNotFound, c.Repo())
		}

		for _, r := range releases {
			if r.Draft && r.TagName == tag {
				return r.release(), nil
			}
		}

		if len(releases) < releasesPage {
			return Release{}, fmt.Errorf("%w: %s has no release for the tag %s", releasechanges.ErrReleaseNotFound, c.Repo(), tag)
		}
	}
}

// UpdateReleaseBody rewrites the description of release id, and nothing else:
// what is not in the request stays as it is, the draft, pre-release and latest
// state included.
func (c *Client) UpdateReleaseBody(ctx context.Context, id int64, body string) (Release, error) {
	payload, err := json.Marshal(struct {
		Body string `json:"body"`
	}{body})
	if err != nil {
		return Release{}, fmt.Errorf("encode the release: %w", err)
	}

	var response releaseResponse

	endpoint := c.repoPath() + "/releases/" + strconv.FormatInt(id, 10)

	if err := c.rest.DoWithContext(ctx, http.MethodPatch, endpoint, bytes.NewReader(payload), &response); err != nil {
		return Release{}, c.mapErrorFor(err, releasechanges.ErrForbidden, needsReleaseWrite+": "+c.Repo(), needsReleaseWrite)
	}

	slog.Debug("release written", "repo", c.Repo(), "id", id, "tag", response.TagName)

	return response.release(), nil
}
