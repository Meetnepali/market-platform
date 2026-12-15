package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/utkrusht/market-platform/backend/internal/market"
)

func TestWeekAgoCache(t *testing.T) {
	fail := false
	c := &WeekAgoCache{
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		m:   map[string]float64{},
		load: func(context.Context) (map[string]float64, error) {
			if fail {
				return nil, errors.New("redis down")
			}
			return map[string]float64{"NSE:TCS": 4100.5}, nil
		},
	}
	if c.Get(market.NSE, "TCS") != 0 {
		t.Error("empty cache must return 0")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := c.Get(market.NSE, "TCS"); got != 4100.5 {
		t.Errorf("got %v", got)
	}
	// Exchange is part of the key; unknown symbols give 0.
	if c.Get(market.BSE, "TCS") != 0 || c.Get(market.NSE, "NOPE") != 0 {
		t.Error("wrong exchange / unknown symbol must return 0")
	}
	// A failed refresh keeps the last good data.
	fail = true
	if err := c.Refresh(context.Background()); err == nil {
		t.Error("expected the refresh error")
	}
	if got := c.Get(market.NSE, "TCS"); got != 4100.5 {
		t.Errorf("stale data lost after failed refresh: %v", got)
	}
}
