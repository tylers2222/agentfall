package domain

import "time"

// PullRequest is one GitHub pull request as last polled.
type PullRequest struct {
	Repo     string     `json:"repo"` // owner/name
	Number   int        `json:"number"`
	Title    string     `json:"title"`
	URL      string     `json:"url"`
	HeadRef  string     `json:"headRef"`
	BaseRef  string     `json:"baseRef"`
	State    string     `json:"state"` // OPEN, CLOSED or MERGED
	MergedAt *time.Time `json:"mergedAt,omitempty"`
	BasePR   int        `json:"basePr,omitempty"` // PR in the same repo whose head branch is this PR's base: a stack
}

type PRStore interface {
	// UpsertPRs stores the given PRs of one repo, replacing earlier copies.
	UpsertPRs(repo string, prs []PullRequest) error
	// PRs returns every stored PR, newest first within each repo.
	PRs() ([]PullRequest, error)
}
