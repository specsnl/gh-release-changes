package github

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/specsnl/gh-release-changes/internal/changes"
	"github.com/specsnl/gh-release-changes/internal/releasechanges"
)

// candidatesBatch is how many numbers one query asks about. Each brings a
// single field, so a release is usually one query.
const candidatesBatch = 100

// candidatesField is the top-level field of the query: the source repository,
// with one aliased issueOrPullRequest field per number under it.
const candidatesField = "repository"

// needsIssuesRead is why GitHub refuses the check as a whole.
const needsIssuesRead = "checking the issue references in titles needs Issues: read access to the repository"

func candidateAlias(n int) string { return "n" + strconv.Itoa(n) }

// CheckIssues asks which of numbers are issues of the client's repository, in
// as few GraphQL queries as the batch size allows; none for no numbers.
//
// A pull request and a number that does not exist are left out, and logged at
// debug level. A number GitHub gives no answer about, because the token may
// not read it, lands in Unreadable with GitHub's reason. Only a failure of the
// request as a whole is returned as an error.
func (c *Client) CheckIssues(ctx context.Context, numbers []int) (changes.IssueCheck, error) {
	check := changes.IssueCheck{Unreadable: map[int]string{}}

	for len(numbers) > 0 {
		var batch []int

		batch, numbers = cut(numbers, candidatesBatch)

		if err := c.checkIssues(ctx, batch, &check); err != nil {
			return changes.IssueCheck{}, err
		}
	}

	slog.Debug("issue references checked", "repo", c.Repo(), "issues", len(check.Issues), "unreadable", len(check.Unreadable))

	return check, nil
}

func (c *Client) checkIssues(ctx context.Context, batch []int, check *changes.IssueCheck) error {
	aliases := make([]string, len(batch))
	for i, n := range batch {
		aliases[i] = fmt.Sprintf("%s: issueOrPullRequest(number: %d) { __typename }", candidateAlias(n), n)
	}

	query := fmt.Sprintf(`query($owner: String!, $name: String!) {
  %s: repository(owner: $owner, name: $name) {
    %s
  }
}
`, candidatesField, strings.Join(aliases, "\n    "))

	var data struct {
		Repository map[string]*struct {
			Typename string `json:"__typename"`
		} `json:"repository"`
	}

	err := c.gql.DoWithContext(ctx, query, map[string]any{"owner": c.repo.Owner, "name": c.repo.Name}, &data)

	reasons, err := graphQLReasons(err)
	if err != nil {
		return c.mapErrorFor(err, releasechanges.ErrRepoNotFound, c.Repo(), needsIssuesRead)
	}

	// Without this, a repository that is not found would pass for one in which
	// none of the numbers exist.
	if reasons[candidatesField].kind == graphQLNotFound {
		return fmt.Errorf("%w: %s", releasechanges.ErrRepoNotFound, c.Repo())
	}

	for _, n := range batch {
		if node := data.Repository[candidateAlias(n)]; node != nil {
			if node.Typename == "Issue" {
				check.Issues = append(check.Issues, n)
			} else {
				slog.Debug("reference in a title is not an issue", "number", n, "type", node.Typename)
			}

			continue
		}

		reason := reasonFor(reasons, candidatesField, candidateAlias(n))
		if reason.kind == graphQLNotFound {
			slog.Debug("reference in a title does not exist", "number", n)

			continue
		}

		check.Unreadable[n] = reason.message
	}

	return nil
}
