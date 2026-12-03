package domain

import (
	"fmt"
	"testing"
	"time"
)

func TestIdleBreaks(t *testing.T) {
	m := int64(time.Minute)
	for _, c := range []struct {
		name   string
		busy   []Interval // minutes
		end    int64
		breaks string
		idle   time.Duration
	}{
		{"long night", []Interval{{1279, 1320}, {0, 49}, {48, 302}}, 1320, "[{302 1279}]", 977 * time.Minute},
		{"short pause in long work stays", []Interval{{0, 300}, {320, 600}}, 600, "[]", 0},
		{"short pause counts as idle beside a break", []Interval{{0, 300}, {310, 600}, {1000, 1010}}, 1010, "[{600 1000}]", 410 * time.Minute},
		{"short trace", []Interval{{0, 2}, {10, 12}}, 12, "[{2 10}]", 8 * time.Minute},
		{"before the first task and after the last", []Interval{{30, 40}}, 90, "[{0 30} {40 90}]", 80 * time.Minute},
		{"nested tasks", []Interval{{0, 100}, {10, 20}, {90, 100}}, 100, "[]", 0},
		{"no tasks", nil, 100, "[]", 0},
	} {
		busy := make([]Interval, len(c.busy))
		for i, b := range c.busy {
			busy[i] = Interval{b.Start * m, b.End * m}
		}
		got, idle := IdleBreaks(busy, 0, c.end*m)
		for i := range got {
			got[i] = Interval{got[i].Start / m, got[i].End / m}
		}
		if fmt.Sprint(got) != c.breaks || idle != c.idle {
			t.Errorf("%s: %v idle %v, want %s idle %v", c.name, got, idle, c.breaks, c.idle)
		}
	}
	// Seconds between tasks are never a break, however short the trace.
	if got, _ := IdleBreaks([]Interval{{0, 1e9}, {30e9, 31e9}}, 0, 31e9); got != nil {
		t.Errorf("30s pause: %v", got)
	}
}
