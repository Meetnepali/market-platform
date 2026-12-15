package ingest

import (
	"context"
	"log/slog"
	"sync"
	"time"

	kitemodels "github.com/zerodha/gokiteconnect/v4/models"
	kiteticker "github.com/zerodha/gokiteconnect/v4/ticker"

	"github.com/utkrusht/market-platform/backend/internal/market"
)

// KiteFeed streams live ticks from Zerodha Kite Connect. It normalizes
// kite ticks into market.Quote and server-stamps IngestTime on receipt.
//
// gokiteconnect's ticker already auto-reconnects with backoff; we layer
// observability (connect/close/error logs, stale detection hooks) and
// token→instrument mapping on top.
type KiteFeed struct {
	apiKey      string
	accessToken string
	log         *slog.Logger

	mu      sync.RWMutex
	byToken map[uint32]Instrument
	ticker  *kiteticker.Ticker

	lastTick time.Time // updated on every tick; used for staleness checks

	weekAgo func(market.Exchange, string) float64 // optional: close five sessions ago
}

// SetWeekAgo supplies the close from five trading days ago, which Kite
// ticks do not carry. Call before Run.
func (k *KiteFeed) SetWeekAgo(fn func(market.Exchange, string) float64) { k.weekAgo = fn }

func NewKiteFeed(apiKey, accessToken string, log *slog.Logger) *KiteFeed {
	return &KiteFeed{
		apiKey:      apiKey,
		accessToken: accessToken,
		log:         log.With("component", "kite_feed"),
		byToken:     map[uint32]Instrument{},
	}
}

func (k *KiteFeed) Run(ctx context.Context, out chan<- market.Quote) error {
	t := kiteticker.New(k.apiKey, k.accessToken)
	t.SetAutoReconnect(true)
	t.SetReconnectMaxRetries(300) // effectively "keep trying all session"
	if err := t.SetReconnectMaxDelay(60 * time.Second); err != nil {
		k.log.Warn("set reconnect delay", "err", err)
	}

	k.mu.Lock()
	k.ticker = t
	k.mu.Unlock()

	t.OnConnect(func() {
		k.log.Info("connected")
		k.resubscribeLocked()
	})
	t.OnReconnect(func(attempt int, delay time.Duration) {
		k.log.Warn("reconnecting", "attempt", attempt, "delay", delay)
	})
	t.OnError(func(err error) {
		k.log.Error("ticker error", "err", err)
	})
	t.OnClose(func(code int, reason string) {
		k.log.Warn("connection closed", "code", code, "reason", reason)
	})
	t.OnNoReconnect(func(attempt int) {
		k.log.Error("gave up reconnecting", "attempts", attempt)
	})

	t.OnTick(func(tick kitemodels.Tick) {
		k.mu.RLock()
		inst, ok := k.byToken[tick.InstrumentToken]
		k.mu.RUnlock()
		if !ok {
			return // tick for an instrument we no longer track
		}

		q := market.Quote{
			Instrument:      inst.Symbol,
			Exchange:        inst.Exchange,
			InstrumentToken: tick.InstrumentToken,
			LTP:             tick.LastPrice,
			Open:            tick.OHLC.Open,
			High:            tick.OHLC.High,
			Low:             tick.OHLC.Low,
			PrevClose:       tick.OHLC.Close,
			Volume:          int64(tick.VolumeTraded),
			OI:              int64(tick.OI),
			OIDayHigh:       int64(tick.OIDayHigh),
			OIDayLow:        int64(tick.OIDayLow),
			EventTime:       tick.Timestamp.Time,
			IngestTime:      time.Now(),
		}
		if len(tick.Depth.Buy) > 0 {
			q.Bid = tick.Depth.Buy[0].Price
		}
		if len(tick.Depth.Sell) > 0 {
			q.Ask = tick.Depth.Sell[0].Price
		}
		if k.weekAgo != nil {
			q.WeekAgoClose = k.weekAgo(inst.Exchange, inst.Symbol)
		}
		if q.LTP <= 0 {
			return // never traded (e.g. an idle bond series): nothing to record
		}
		if err := q.Validate(); err != nil {
			k.log.Warn("dropping invalid tick", "instrument", inst.Symbol, "err", err)
			return
		}
		k.lastTick = time.Now()

		select {
		case out <- q:
		case <-ctx.Done():
		default:
			// Publisher is saturated: drop the oldest semantics are handled
			// by the stream MAXLEN; here we drop this tick rather than block
			// the socket reader. Latest-state is repaired by the next tick.
			k.log.Warn("publish channel full, dropping tick", "instrument", inst.Symbol)
		}
	})

	// ServeWithContext blocks until ctx is cancelled.
	t.ServeWithContext(ctx)
	return ctx.Err()
}

// subscribeBatch is how many tokens go into one subscribe message. One
// message for thousands of tokens is rejected by the broker ("Message too
// big"), so large sets are sent in slices.
const subscribeBatch = 500

// Chunk splits tokens into slices of at most n.
func Chunk(tokens []uint32, n int) [][]uint32 {
	var out [][]uint32
	for n > 0 && len(tokens) > 0 {
		end := min(n, len(tokens))
		out = append(out, tokens[:end])
		tokens = tokens[end:]
	}
	return out
}

// Subscribe replaces the active instrument set (called at boot and on
// market:resubscribe notifications). Tokens that left the set are
// unsubscribed so the F&O window can move without filling the broker's
// per-connection limit.
func (k *KiteFeed) Subscribe(instruments []Instrument) error {
	k.mu.Lock()
	old := k.byToken
	k.byToken = make(map[uint32]Instrument, len(instruments))
	for _, in := range instruments {
		k.byToken[in.Token] = in
	}
	var removed []uint32
	for tok := range old {
		if _, still := k.byToken[tok]; !still {
			removed = append(removed, tok)
		}
	}
	k.mu.Unlock()

	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.ticker != nil {
		for _, batch := range Chunk(removed, subscribeBatch) {
			if err := k.ticker.Unsubscribe(batch); err != nil {
				k.log.Error("unsubscribe failed", "err", err)
			}
		}
		k.resubscribeLocked()
	}
	return nil
}

func (k *KiteFeed) resubscribeLocked() {
	tokens := make([]uint32, 0, len(k.byToken))
	for tok := range k.byToken {
		tokens = append(tokens, tok)
	}
	if len(tokens) == 0 {
		return
	}
	for _, batch := range Chunk(tokens, subscribeBatch) {
		if err := k.ticker.Subscribe(batch); err != nil {
			k.log.Error("subscribe failed", "err", err)
			return
		}
		// Full mode gives OHLC + depth + open interest, which the rule engine needs.
		if err := k.ticker.SetMode(kiteticker.ModeFull, batch); err != nil {
			k.log.Error("set mode failed", "err", err)
		}
	}
	k.log.Info("subscribed", "instruments", len(tokens))
}
