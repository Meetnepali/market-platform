// ingestion consumes the provider market-data feed and publishes
// normalized quotes into Redis.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/errgroup"

	"github.com/utkrusht/market-platform/backend/internal/config"
	"github.com/utkrusht/market-platform/backend/internal/ingest"
	"github.com/utkrusht/market-platform/backend/internal/market"
	"github.com/utkrusht/market-platform/backend/internal/platform"
)

// fnoRefreshEvery is how often the F&O strike window is re-centred.
const fnoRefreshEvery = 5 * time.Minute

// fnoFirstRefresh is the first re-centre after boot, once index prices exist.
const fnoFirstRefresh = 20 * time.Second

func main() {
	if err := run(); err != nil && err != context.Canceled {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := newLogger(cfg)

	// FEED selects the market data source:
	//   kite  (default) — live broker WebSocket, needs credentials
	//   yahoo           — real delayed prices, free, no credentials
	//   sim             — random-walk generator, fully offline
	feedKind := os.Getenv("FEED")
	simMode := feedKind == "sim"
	// Only the Kite feed can price derivatives; sim and yahoo cannot.
	withFno := feedKind == "kite" || feedKind == ""

	if feedKind == "kite" || feedKind == "" {
		if err := cfg.Require(map[string]string{
			"DATABASE_URL":      cfg.DatabaseURL,
			"KITE_API_KEY":      cfg.KiteAPIKey,
			"KITE_ACCESS_TOKEN": cfg.KiteAccessToken,
		}); err != nil {
			return err
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rdb, err := platform.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		return err
	}
	defer rdb.Close()

	var feed ingest.Feed
	var weekAgo *ingest.WeekAgoCache // Kite only
	var db *pgxpool.Pool
	switch feedKind {
	case "sim":
		log.Warn("running with SIMULATED market data (FEED=sim)")
		feed = ingest.NewSimFeed()
	case "yahoo":
		log.Warn("running with Yahoo Finance data (FEED=yahoo) — real but delayed, dev use only")
		feed = ingest.NewYahooFeed(log, 5*time.Second)
	default:
		kf := ingest.NewKiteFeed(cfg.KiteAPIKey, cfg.KiteAccessToken, log)
		weekAgo = ingest.NewWeekAgoCache(rdb, log)
		kf.SetWeekAgo(weekAgo.Get)
		feed = kf
	}

	// Load the instrument universe from Supabase when a database is
	// configured (kite and yahoo need real token/symbol mappings; sim
	// falls back to its built-in universe without one).
	if cfg.DatabaseURL != "" && !simMode {
		db, err = platform.NewPostgres(ctx, cfg.DirectDatabaseURL)
		if err != nil {
			return err
		}
		defer db.Close()
		// Initial subscription = every active instrument referenced by an
		// enabled strategy or a watchlist.
		if err := subscribeActive(ctx, db, rdb, feed, withFno, log); err != nil {
			return err
		}
	}
	pub := ingest.NewPublisher(rdb, log)

	// Sized for the burst of snapshot ticks the broker sends right after
	// subscribing (one per instrument, thousands at once).
	quotes := make(chan market.Quote, 65536)
	g, ctx := errgroup.WithContext(ctx)

	if weekAgo != nil {
		g.Go(func() error { return weekAgo.Run(ctx) })
	}
	g.Go(func() error { return feed.Run(ctx, quotes) })
	g.Go(func() error { return pub.Run(ctx, quotes) })

	// React to universe changes signalled by the api.
	if db != nil {
		g.Go(func() error {
			sub := rdb.Subscribe(ctx, platform.ChanResubscribe)
			defer sub.Close()
			ch := sub.Channel()
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ch:
					if err := subscribeActive(ctx, db, rdb, feed, withFno, log); err != nil {
						log.Error("resubscribe failed", "err", err)
					}
				}
			}
		})
	}

	// The F&O strike window is centred on the live price, so re-centre it
	// as the market moves. Also picks up spot prices that were not yet in
	// Redis at boot.
	if db != nil && withFno {
		g.Go(func() error {
			// At boot the underlying's price may not be in Redis yet, so the
			// first pass can only pick futures: look again soon, then settle
			// into the regular interval.
			wait := fnoFirstRefresh
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(wait):
					wait = fnoRefreshEvery
					if err := subscribeActive(ctx, db, rdb, feed, withFno, log); err != nil {
						log.Error("fno refresh failed", "err", err)
					}
				}
			}
		})
	}

	log.Info("ingestion running")
	return g.Wait()
}

// subscribeActive builds the instrument universe and pushes it to the feed.
//
// On the Kite feed the broker caps how many instruments one connection may
// stream, so the universe is built in priority order and never exceeds
// ingest.MaxSubscriptions:
//  1. the indices (always kept: F&O needs their price),
//  2. the F&O strike window around each underlying's price,
//  3. shares from enabled strategies and watchlists fill the rest, ordered
//     by: used by an enabled strategy, has F&O, NSE before BSE, then name.
//
// Strategies can cover the whole market (thousands of shares), so they get
// no special exemption from the cap. The sim and yahoo feeds have no such
// limit and take everything.
func subscribeActive(ctx context.Context, db *pgxpool.Pool, rdb *redis.Client, feed ingest.Feed, withFno bool, log *slog.Logger) error {
	universe, err := queryInstruments(ctx, db, `
		select i.id, i.exchange, i.symbol, coalesce(i.provider_token, 0)
		from instruments i
		where i.active and i.kind = 'INDEX'`)
	if err != nil {
		return err
	}

	room := 1 << 30 // effectively unlimited
	if withFno {
		room = ingest.MaxSubscriptions - len(universe)
		fno, err := ingest.LoadFnoUniverse(ctx, db, rdb, len(universe), log)
		if err != nil {
			// Shares keep streaming even if the F&O rules cannot be read.
			log.Error("load fno universe failed", "err", err)
		}
		universe = append(universe, fno...)
		room -= len(fno)
		log.Info("fno contracts selected", "count", len(fno))
	}

	chosen := make([]int64, len(universe))
	for i, in := range universe {
		chosen[i] = in.ID
	}
	if room > 0 {
		shares, err := queryInstruments(ctx, db, `
			select i.id, i.exchange, i.symbol, coalesce(i.provider_token, 0)
			from instruments i
			where i.active and i.provider_token is not null
			  and i.id <> all($1)
			  and (exists (select 1 from watchlist_items wi where wi.instrument_id = i.id)
			       or exists (select 1 from strategy_instruments si
			                  join strategies s on s.id = si.strategy_id and s.enabled
			                  where si.instrument_id = i.id))
			order by
			  exists (select 1 from strategy_instruments si
			          join strategies s on s.id = si.strategy_id and s.enabled
			          where si.instrument_id = i.id) desc,
			  exists (select 1 from instruments d
			          where d.underlying = i.symbol and d.kind in ('FUT','CE','PE')) desc,
			  (i.exchange = 'NSE') desc,
			  i.symbol
			limit $2`, chosen, room)
		if err != nil {
			return err
		}
		universe = append(universe, shares...)
	}
	if withFno && len(universe) >= ingest.MaxSubscriptions {
		log.Warn("more instruments wanted than the broker allows; lowest-priority shares are not streamed",
			"streamed", len(universe), "limit", ingest.MaxSubscriptions)
	}
	log.Info("instrument universe loaded", "count", len(universe))
	return feed.Subscribe(universe)
}

func queryInstruments(ctx context.Context, db *pgxpool.Pool, sql string, args ...any) ([]ingest.Instrument, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ingest.Instrument
	for rows.Next() {
		var in ingest.Instrument
		var token int64
		if err := rows.Scan(&in.ID, &in.Exchange, &in.Symbol, &token); err != nil {
			return nil, err
		}
		in.Token = uint32(token)
		out = append(out, in)
	}
	return out, rows.Err()
}

func newLogger(cfg *config.Config) *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(cfg.LogLevel))
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})).With("service", "ingestion")
	slog.SetDefault(log)
	return log
}
