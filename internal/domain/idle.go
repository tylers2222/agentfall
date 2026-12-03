package domain

import (
	"cmp"
	"slices"
	"time"
)

// Interval is a stretch of time, in Unix nanoseconds.
type Interval struct{ Start, End int64 }

// IdleBreaks finds the long stretches between start and end in which none of
// the busy intervals (a trace's tasks) ran. A stretch is long when it lasts at
// least a minute and at least a tenth of the working time, so a pause that
// would hardly show on the axis stays on it.
//
// idle is all the time nothing ran, short pauses included. It is zero when
// there are no breaks: then the plain duration says enough. With no busy
// intervals there is nothing to judge by, and no breaks.
func IdleBreaks(busy []Interval, start, end int64) (breaks []Interval, idle time.Duration) {
	if len(busy) == 0 {
		return nil, 0
	}
	busy = slices.Clone(busy)
	slices.SortFunc(busy, func(a, b Interval) int { return cmp.Compare(a.Start, b.Start) })
	var gaps []Interval
	var total int64
	gap := func(from, to int64) {
		if to > from {
			gaps = append(gaps, Interval{from, to})
			total += to - from
		}
	}
	at := start
	for _, b := range busy {
		gap(at, min(b.Start, end))
		at = max(at, b.End)
	}
	gap(at, end)

	long := max(int64(time.Minute), (end-start-total)/10)
	for _, g := range gaps {
		if g.End-g.Start >= long {
			breaks = append(breaks, g)
		}
	}
	if len(breaks) == 0 {
		return nil, 0
	}
	return breaks, time.Duration(total)
}
