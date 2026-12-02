package github

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/tylers2222/agentfall/internal/domain"
)

type fakeStore struct {
	byRepo map[string][]domain.PullRequest
}

func (f *fakeStore) UpsertPRs(repo string, p []domain.PullRequest) error {
	f.byRepo[repo] = p
	return nil
}
func (f *fakeStore) PRs() ([]domain.PullRequest, error) { return nil, nil }

const ghJSON = `[
 {"number":13,"title":"slice 2","url":"u13","headRefName":"home-2","baseRefName":"home","state":"OPEN","mergedAt":null},
 {"number":12,"title":"slice 1","url":"u12","headRefName":"home","baseRefName":"master","state":"MERGED","mergedAt":"2026-11-30T01:02:03Z"},
 {"number":11,"title":"old","url":"u11","headRefName":"home","baseRefName":"master","state":"CLOSED","mergedAt":""}
]`

// The sort:updated-desc page brings in an old PR the default page misses.
const updatedJSON = `[
 {"number":3,"title":"old but updated","url":"u3","headRefName":"fix","baseRefName":"home-2","state":"OPEN","mergedAt":null},
 {"number":13,"title":"slice 2","url":"u13","headRefName":"home-2","baseRefName":"home","state":"OPEN","mergedAt":null}
]`

func TestPollEachRepoAndMarkStacks(t *testing.T) {
	st := &fakeStore{byRepo: map[string][]domain.PullRequest{}}
	var asked []string
	p := &Poller{Limit: 100, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Run: func(_ context.Context, a ...string) ([]byte, error) {
			asked = append(asked, a[3])
			for _, x := range a {
				if x == "--search" {
					return []byte(updatedJSON), nil
				}
			}
			return []byte(ghJSON), nil
		}}
	for _, r := range []string{"o/a", "o/b"} {
		if err := p.PollRepo(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	if len(asked) != 4 || asked[2] != "o/b" || len(st.byRepo["o/b"]) != 4 {
		t.Fatalf("asked %v, stored %v", asked, st.byRepo)
	}
	got := map[int]domain.PullRequest{}
	for _, pr := range st.byRepo["o/a"] {
		got[pr.Number] = pr
	}
	if got[13].BasePR != 12 || got[13].Repo != "o/a" || got[13].MergedAt != nil {
		t.Errorf("stack: %+v", got[13])
	}
	if got[3].BasePR != 13 || got[3].Title != "old but updated" {
		t.Errorf("updated-sorted page not merged: %+v", got[3])
	}
	if got[12].BasePR != 0 || got[12].MergedAt == nil || got[11].MergedAt != nil {
		t.Errorf("12: %+v, 11: %+v", got[12], got[11])
	}
}
