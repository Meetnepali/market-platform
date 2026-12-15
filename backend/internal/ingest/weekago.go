package ingest

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/utkrusht/market-platform/backend/internal/market"
	"github.com/utkrusht/market-platform/backend/internal/platform"
)

// WeekAgoCache holds each stock's close from five trading days ago, read
// from the hash the scanner fills. Feeds that carry no weekly context (Kite)
// use it so the 1-week move and the weekly strategies work.
type WeekAgoCache struct {
	load func(ctx context.Context) (map[string]float64, error)
	log  *slog.Logger

	mu sync.RWMutex
	m  map[string]float64
}

func NewWeekAgoCache(rdb *redis.Client, log *slog.Logger) *WeekAgoCache {
	return &WeekAgoCache{
		log: log.With("component", "weekago"),
		m:   map[string]float64{},
		load: func(ctx context.Context) (map[string]float64, error) {
			raw, err := rdb.HGetAll(ctx, platform.KeyWeekAgo).Result()
			if err != nil {
				return nil, err
			}
			out := make(map[string]float64, len(raw))
			for k, v := range raw {
				if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
					out[k] = f
				}
			}
			return out, nil
		},
	}
}

// Get returns the week-ago close, or 0 when unknown.
func (c *WeekAgoCache) Get(ex market.Exchange, symbol string) float64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.m[string(ex)+":"+symbol]
}

// Refresh reloads the cache once.
func (c *WeekAgoCache) Refresh(ctx context.Context) error {
	m, err := c.load(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.m = m
	c.mu.Unlock()
	c.log.Info("week-ago closes loaded", "stocks", len(m))
	return nil
}

// Run keeps the cache fresh, so a scanner run while ingestion is up is
// picked up without a restart.
func (c *WeekAgoCache) Run(ctx context.Context) error {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		if err := c.Refresh(ctx); err != nil {
			c.log.Error("week-ago refresh failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
