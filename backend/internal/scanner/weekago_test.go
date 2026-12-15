package scanner

import (
	"testing"
	"time"
)

// bars builds one daily bar per weekday at 09:15 IST ending on lastDay, with
// closes 100, 101, 102, ... so the expected base is easy to read off.
func barsEnding(lastDay time.Time, n int) []Bar {
	var out []Bar
	d := lastDay
	for len(out) < n {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			out = append([]Bar{{Time: d}}, out...)
		}
		d = d.AddDate(0, 0, -1)
	}
	for i := range out {
		out[i].Close = 100 + float64(i)
	}
	return out
}

func istTime(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, ist)
}

func TestWeekAgoClose(t *testing.T) {
	// Last completed session is Mon 14 Dec; bars Mon 7 Dec .. Mon 14 Dec are
	// the last six sessions (closes 100..105 at the end of a longer series).
	h := &History{Bars: barsEnding(istTime(2026, 12, 14, 9, 15), 30)} // closes 100..129
	last := h.Bars[len(h.Bars)-1].Close                               // 129 = Mon 14 Dec

	// Tuesday 15 Dec before any Tuesday bar exists: five sessions ago is the
	// close four bars before Monday's.
	if got := WeekAgoClose(h, istTime(2026, 12, 15, 9, 0)); got != last-4 {
		t.Errorf("morning: got %v, want %v", got, last-4)
	}
	// The same answer later that day, even if a partial Tuesday bar has arrived
	// (a scan run mid-session or after the close must not shift the base).
	h2 := &History{Bars: append(append([]Bar{}, h.Bars...), Bar{Time: istTime(2026, 12, 15, 9, 15), Close: 999})}
	if got := WeekAgoClose(h2, istTime(2026, 12, 15, 16, 0)); got != last-4 {
		t.Errorf("same day with today's bar present: got %v, want %v", got, last-4)
	}
	// The next day the base moves forward by exactly one session (Tuesday is now
	// the last completed one), and Tuesday's own close (999) is never the base.
	if got := WeekAgoClose(h2, istTime(2026, 12, 16, 9, 0)); got != last-3 {
		t.Errorf("next day: got %v, want %v", got, last-3)
	}
}

func TestWeekAgoCloseNeedsHistory(t *testing.T) {
	short := &History{Bars: barsEnding(istTime(2026, 12, 14, 9, 15), 4)}
	if got := WeekAgoClose(short, istTime(2026, 12, 15, 9, 0)); got != 0 {
		t.Errorf("too little history should give 0, got %v", got)
	}
	if got := WeekAgoClose(&History{}, istTime(2026, 12, 15, 9, 0)); got != 0 {
		t.Errorf("no bars should give 0, got %v", got)
	}
}

func TestIstDateUsesIndianCalendar(t *testing.T) {
	// 23:00 UTC on the 14th is already the 15th in India.
	late := time.Date(2026, 12, 14, 23, 0, 0, 0, time.UTC)
	if got := istDate(late); got.Day() != 15 {
		t.Errorf("got %v, want the 15th", got)
	}
}
