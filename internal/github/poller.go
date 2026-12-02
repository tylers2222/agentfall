// Package github polls pull requests with the gh CLI. No webhooks: those
// need a public URL. Spans are linked to PRs at read time, by PR number or
// branch, so the poller knows nothing about spans.
package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"strconv"
	"time"

	"github.com/tylers2222/agentfall/internal/domain"
)

// Runner runs gh with args and returns stdout. Swapped out in tests.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// ExecRunner runs the gh binary at path.
func ExecRunner(path string) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		out, err := exec.CommandContext(ctx, path, args...).Output()
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("gh: %w: %s", err, ee.Stderr)
		}
		return out, err
	}
}

type Poller struct {
	Repos    []string // owner/name
	Interval time.Duration
	Limit    int // most recent PRs per repo; older ones stay stored
	Store    domain.PRStore
	Run      Runner
	Log      *slog.Logger
}

// Start polls at once, then every Interval, until ctx is cancelled.
func (p *Poller) Start(ctx context.Context) {
	tick := time.NewTicker(p.Interval)
	defer tick.Stop()
	for {
		for _, repo := range p.Repos {
			if err := p.PollRepo(ctx, repo); err != nil && ctx.Err() == nil {
				p.Log.Warn("pr poll failed", "repo", repo, "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type ghPR struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	State       string `json:"state"`
	MergedAt    string `json:"mergedAt"`
}

// PollRepo reads the newest PRs and the most recently updated ones, so a PR
// older than the newest Limit still updates when it changes.
func (p *Poller) PollRepo(ctx context.Context, repo string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	seen := map[int]bool{}
	var raw []ghPR
	for _, extra := range [][]string{nil, {"--search", "sort:updated-desc"}} {
		args := append([]string{"pr", "list", "--repo", repo, "--state", "all", "--limit", strconv.Itoa(p.Limit),
			"--json", "number,title,url,headRefName,baseRefName,state,mergedAt"}, extra...)
		out, err := p.Run(ctx, args...)
		if err != nil {
			return err
		}
		var page []ghPR
		if err := json.Unmarshal(out, &page); err != nil {
			return fmt.Errorf("decode gh output: %w", err)
		}
		for _, r := range page {
			if !seen[r.Number] {
				seen[r.Number] = true
				raw = append(raw, r)
			}
		}
	}
	return p.Store.UpsertPRs(repo, stack(repo, raw))
}

// stack converts gh output and marks stacked PRs: a PR whose base branch is
// another PR's head branch sits on that PR. If several PRs share that head,
// the newest wins.
func stack(repo string, raw []ghPR) []domain.PullRequest {
	headToPR := map[string]int{}
	for _, r := range raw {
		if r.Number > headToPR[r.HeadRefName] {
			headToPR[r.HeadRefName] = r.Number
		}
	}
	prs := make([]domain.PullRequest, 0, len(raw))
	for _, r := range raw {
		pr := domain.PullRequest{
			Repo: repo, Number: r.Number, Title: r.Title, URL: r.URL, State: r.State,
			HeadRef: r.HeadRefName, BaseRef: r.BaseRefName,
		}
		if base := headToPR[r.BaseRefName]; base != 0 && base != r.Number {
			pr.BasePR = base
		}
		if t, err := time.Parse(time.RFC3339, r.MergedAt); err == nil && t.Year() > 1 {
			pr.MergedAt = &t
		}
		prs = append(prs, pr)
	}
	return prs
}
