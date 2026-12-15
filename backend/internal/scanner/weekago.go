package scanner

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/utkrusht/market-platform/backend/internal/platform"
)

var ist = time.FixedZone("IST", 5*3600+1800)

// istDate is the IST calendar date of t, as a UTC-midnight time.
func istDate(t time.Time) time.Time {
	y, m, d := t.In(ist).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// WeekAgoClose is the close five trading days before today: the base a
// "1-week move" is measured from. Bars dated today (a scan run after the
// close, or mid-session) are ignored, so the answer does not depend on when
// in the day the scan runs. Returns 0 when there is not enough history.
func WeekAgoClose(h *History, today time.Time) float64 {
	t := istDate(today)
	last := -1
	for i := len(h.Bars) - 1; i >= 0; i-- {
		if istDate(h.Bars[i].Time).Before(t) {
			last = i // the most recent completed session
			break
		}
	}
	// Today is five sessions after the close four bars before the last one.
	if last < 4 {
		return 0
	}
	return h.Bars[last-4].Close
}

// publishWeekAgo writes every stock's week-ago close to Redis in one hash.
func publishWeekAgo(ctx context.Context, rdb *redis.Client, exchange string, histories map[string]*History, now time.Time) (int, error) {
	fields := make(map[string]any, len(histories))
	for sym, h := range histories {
		if c := WeekAgoClose(h, now); c > 0 {
			fields[exchange+":"+sym] = c
		}
	}
	if len(fields) == 0 {
		return 0, nil
	}
	pipe := rdb.Pipeline()
	pipe.HSet(ctx, platform.KeyWeekAgo, fields)
	pipe.Expire(ctx, platform.KeyWeekAgo, 5*24*time.Hour)
	_, err := pipe.Exec(ctx)
	return len(fields), err
}
