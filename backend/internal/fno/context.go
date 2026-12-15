package fno

import (
	"math"
	"sync"
	"time"

	"github.com/utkrusht/market-platform/backend/internal/market"
)

// ist is the market's clock. "Today" and "days to expiry" are always
// counted in IST, whatever timezone the server runs in.
var ist = time.FixedZone("IST", 5*3600+1800)

// TradingDay is the IST calendar date, used to key per-day baselines.
func TradingDay(now time.Time) string { return now.In(ist).Format("2006-01-02") }

// Snapshot is a contract joined to its context: what it is a bet on, how
// that is doing, how far the strike sits from it, and how long is left.
// Zero values with a false Has* flag mean "not known yet".
type Snapshot struct {
	Info

	DaysToExpiry int
	Price        float64
	PriceChgPct  float64 // the contract's own move today

	Spot             float64 // underlying price; 0 = unknown
	UnderlyingChgPct float64
	HasUnderlying    bool

	OI          int64
	OIChangePct float64 // vs. the first reading we saw today
	HasOIChange bool

	SpreadPct float64 // (ask-bid)/mid; only meaningful when HasSpread
	HasSpread bool
}

type spotTick struct{ ltp, chgPct float64 }

// Context remembers the latest price of every non-derivative instrument
// it sees, so a contract tick can be joined to its underlying.
type Context struct {
	mu    sync.RWMutex
	spots map[string]spotTick // "NSE:NIFTY 50" → latest
}

func NewContext() *Context { return &Context{spots: map[string]spotTick{}} }

func spotKey(ex market.Exchange, symbol string) string { return string(ex) + ":" + symbol }

// Observe records a tick if it is an underlying (cash/index) price.
func (c *Context) Observe(q *market.Quote) {
	if q.Exchange.IsDerivative() {
		return
	}
	c.mu.Lock()
	c.spots[spotKey(q.Exchange, q.Instrument)] = spotTick{ltp: q.LTP, chgPct: q.ChangePercent()}
	c.mu.Unlock()
}

// Snapshot joins a derivative tick to its contract facts and underlying.
// oiBase is the open interest first seen today (0 = unknown).
func (c *Context) Snapshot(q *market.Quote, info Info, oiBase int64, now time.Time) Snapshot {
	s := Snapshot{
		Info:         info,
		DaysToExpiry: DaysToExpiry(info.Expiry, now),
		Price:        q.LTP,
		PriceChgPct:  q.ChangePercent(),
		OI:           q.OI,
	}

	ex, sym := market.SpotRef(info.Underlying)
	c.mu.RLock()
	sp, ok := c.spots[spotKey(ex, sym)]
	c.mu.RUnlock()
	if ok && sp.ltp > 0 {
		s.Spot, s.UnderlyingChgPct, s.HasUnderlying = sp.ltp, sp.chgPct, true
	}

	if q.OI > 0 && oiBase > 0 {
		s.OIChangePct = float64(q.OI-oiBase) / float64(oiBase) * 100
		s.HasOIChange = true
	}
	if q.Bid > 0 && q.Ask > 0 && q.Ask >= q.Bid {
		s.SpreadPct = (q.Ask - q.Bid) / ((q.Ask + q.Bid) / 2) * 100
		s.HasSpread = true
	}
	return s
}

// DaysToExpiry counts calendar days from today (IST) to the expiry date.
// A contract expiring today has 0 days left.
func DaysToExpiry(expiry, now time.Time) int {
	n := now.In(ist)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	exp := time.Date(expiry.Year(), expiry.Month(), expiry.Day(), 0, 0, 0, 0, time.UTC)
	return int(math.Round(exp.Sub(today).Hours() / 24))
}

// Moneyness is how far in the money the contract is, as a percentage of
// the strike: positive = in the money, negative = out of the money. Calls
// are in the money above the strike, puts below it. Futures have no strike.
func (s Snapshot) Moneyness() (float64, bool) {
	if s.Spot <= 0 || s.Strike <= 0 {
		return 0, false
	}
	switch s.Kind {
	case "CE":
		return (s.Spot - s.Strike) / s.Strike * 100, true
	case "PE":
		return (s.Strike - s.Spot) / s.Strike * 100, true
	}
	return 0, false
}

// Metrics are the F&O words the rule engine understands. Anything not yet
// known is left out, which makes a rule that needs it quietly wait.
func (s Snapshot) Metrics() map[string]float64 {
	m := map[string]float64{"days_to_expiry": float64(s.DaysToExpiry)}
	if s.OI > 0 {
		m["oi"] = float64(s.OI)
	}
	if s.HasOIChange {
		m["oi_change_percent"] = s.OIChangePct
	}
	if s.Kind == "CE" || s.Kind == "PE" {
		m["premium_change_percent"] = s.PriceChgPct
	}
	if s.HasUnderlying {
		m["underlying_change_percent"] = s.UnderlyingChgPct
	}
	if mn, ok := s.Moneyness(); ok {
		m["moneyness_pct"] = mn
	}
	return m
}
