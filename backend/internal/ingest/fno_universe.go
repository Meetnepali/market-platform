package ingest

import (
	"context"
	"log/slog"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"github.com/utkrusht/market-platform/backend/internal/fno"
	"github.com/utkrusht/market-platform/backend/internal/market"
	"github.com/utkrusht/market-platform/backend/internal/platform"
)

// istZone is the market's clock: a contract that expired today in India is
// gone, whatever timezone the server runs in.
var istZone = time.FixedZone("IST", 5*3600+1800)

// MaxSubscriptions is how many instruments we stream at once. Kite's client
// rejects more than 4,000 per connection (and documents 3,000), so this
// stays at the documented figure. The universe is built to fit under it
// rather than letting the broker reject the whole subscription.
const MaxSubscriptions = 3000

// WatchRule says which contracts to stream for one underlying. Rows come
// from the fno_watch table.
type WatchRule struct {
	Underlying      string
	Expiries        int  // nearest N option expiries
	StrikesEachSide int  // strikes either side of the at-the-money strike
	IncludeFuture   bool // nearest future
	// PlanDays: also stream the first expiry with at least this many days
	// left when the nearest ones are all closer. That is the expiry a trade
	// plan buys (fno.MinIdeaDays), so it must always have live prices.
	PlanDays int
}

// Contract is one row of the derivative contract master.
type Contract struct {
	Instrument
	Kind   string // FUT | CE | PE
	Expiry time.Time
	Strike float64
}

// SelectContracts applies a WatchRule to the full contract list of one
// underlying: the nearest future, plus calls and puts for the strikes
// closest to spot on each of the nearest option expiries. Expired
// contracts are ignored. With no usable spot price only the future is
// returned, since there is nothing to centre the strike window on.
func SelectContracts(all []Contract, spot float64, rule WatchRule, today time.Time) []Contract {
	today = dateOnly(today)
	var live []Contract
	for _, c := range all {
		if !dateOnly(c.Expiry).Before(today) {
			live = append(live, c)
		}
	}

	var out []Contract

	if rule.IncludeFuture {
		var nearest *Contract
		for i := range live {
			c := &live[i]
			if c.Kind == "FUT" && (nearest == nil || c.Expiry.Before(nearest.Expiry)) {
				nearest = c
			}
		}
		if nearest != nil {
			out = append(out, *nearest)
		}
	}

	if spot <= 0 || rule.Expiries <= 0 {
		return out
	}

	// Nearest N distinct option expiries.
	expirySet := map[time.Time]bool{}
	for _, c := range live {
		if c.Kind == "CE" || c.Kind == "PE" {
			expirySet[dateOnly(c.Expiry)] = true
		}
	}
	byDate := make([]time.Time, 0, len(expirySet))
	for e := range expirySet {
		byDate = append(byDate, e)
	}
	sort.Slice(byDate, func(i, j int) bool { return byDate[i].Before(byDate[j]) })
	expiries := byDate
	if len(expiries) > rule.Expiries {
		expiries = byDate[:rule.Expiries]
	}
	if rule.PlanDays > 0 {
		daysLeft := func(e time.Time) int { return int(e.Sub(today).Hours() / 24) }
		covered := false
		for _, e := range expiries {
			if daysLeft(e) >= rule.PlanDays {
				covered = true
				break
			}
		}
		if !covered {
			for _, e := range byDate {
				if daysLeft(e) >= rule.PlanDays {
					expiries = append(append([]time.Time{}, expiries...), e)
					break
				}
			}
		}
	}

	for _, exp := range expiries {
		strikeSet := map[float64]bool{}
		for _, c := range live {
			if (c.Kind == "CE" || c.Kind == "PE") && dateOnly(c.Expiry).Equal(exp) {
				strikeSet[c.Strike] = true
			}
		}
		strikes := make([]float64, 0, len(strikeSet))
		for s := range strikeSet {
			strikes = append(strikes, s)
		}
		sort.Float64s(strikes)
		if len(strikes) == 0 {
			continue
		}

		atm := 0
		for i, s := range strikes {
			if math.Abs(s-spot) < math.Abs(strikes[atm]-spot) {
				atm = i
			}
		}
		lo := max(atm-rule.StrikesEachSide, 0)
		hi := min(atm+rule.StrikesEachSide, len(strikes)-1)
		keep := map[float64]bool{}
		for _, s := range strikes[lo : hi+1] {
			keep[s] = true
		}

		for _, c := range live {
			if (c.Kind == "CE" || c.Kind == "PE") && dateOnly(c.Expiry).Equal(exp) && keep[c.Strike] {
				out = append(out, c)
			}
		}
	}
	return out
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// LoadFnoUniverse reads the enabled fno_watch rules and returns the
// contracts to stream, capped so base+F&O never exceeds MaxSubscriptions.
// baseCount is the size of the non-derivative universe already chosen.
func LoadFnoUniverse(ctx context.Context, db *pgxpool.Pool, rdb *redis.Client, baseCount int, log *slog.Logger) ([]Instrument, error) {
	rules, err := db.Query(ctx, `
		select underlying, expiries, strikes_each_side, include_future
		from fno_watch where enabled order by underlying`)
	if err != nil {
		return nil, err
	}
	var watch []WatchRule
	for rules.Next() {
		var r WatchRule
		if err := rules.Scan(&r.Underlying, &r.Expiries, &r.StrikesEachSide, &r.IncludeFuture); err != nil {
			rules.Close()
			return nil, err
		}
		watch = append(watch, r)
	}
	rules.Close()
	if err := rules.Err(); err != nil {
		return nil, err
	}

	var out []Instrument
	budget := MaxSubscriptions - baseCount
	for _, r := range watch {
		contracts, err := loadContracts(ctx, db, r.Underlying)
		if err != nil {
			return nil, err
		}
		r.PlanDays = fno.MinIdeaDays
		spot := latestSpot(ctx, rdb, r.Underlying)
		if spot <= 0 {
			log.Warn("no spot price yet; subscribing future only", "underlying", r.Underlying)
		}
		for _, c := range SelectContracts(contracts, spot, r, time.Now().In(istZone)) {
			if len(out) >= budget {
				log.Warn("subscription cap reached; skipping remaining contracts",
					"underlying", r.Underlying, "cap", MaxSubscriptions)
				return out, nil
			}
			out = append(out, c.Instrument)
		}
	}
	return out, nil
}

func loadContracts(ctx context.Context, db *pgxpool.Pool, underlying string) ([]Contract, error) {
	rows, err := db.Query(ctx, `
		select id, exchange, symbol, provider_token, kind, expiry, coalesce(strike, 0)
		from instruments
		where underlying = $1 and kind in ('FUT','CE','PE')
		  and active and provider_token is not null and expiry >= (now() at time zone 'Asia/Kolkata')::date`, underlying)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Contract
	for rows.Next() {
		var c Contract
		var token int64
		if err := rows.Scan(&c.ID, &c.Exchange, &c.Symbol, &token, &c.Kind, &c.Expiry, &c.Strike); err != nil {
			return nil, err
		}
		c.Token = uint32(token)
		out = append(out, c)
	}
	return out, rows.Err()
}

// latestSpot returns the underlying's last price from Redis, or 0 when
// it has not been streamed yet.
func latestSpot(ctx context.Context, rdb *redis.Client, underlying string) float64 {
	ex, sym := market.SpotRef(underlying)
	raw, err := rdb.Get(ctx, platform.KeyQuote(string(ex), sym)).Bytes()
	if err != nil {
		return 0
	}
	var q market.Quote
	if err := q.UnmarshalBinary(raw); err != nil {
		return 0
	}
	return q.LTP
}
