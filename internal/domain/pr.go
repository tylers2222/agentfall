package domain

import "time"

type PullRequest struct {
	Repo     string     `json:"repo"`
	Number   int        `json:"number"`
	Title    string     `json:"title"`
	URL      string     `json:"url"`
	HeadRef  string     `json:"headRef"`
	BaseRef  string     `json:"baseRef"`
	State    string     `json:"state"`
	MergedAt *time.Time `json:"mergedAt,omitempty"`
	BasePR   int        `json:"basePr,omitempty"`
}

type PRStore interface {
	UpsertPRs(repo string, prs []PullRequest) error
	PRs() ([]PullRequest, error)
}
