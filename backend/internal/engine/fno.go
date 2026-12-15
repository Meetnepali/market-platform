package engine

import (
	"context"
	"encoding/json"
	"time"

	"github.com/utkrusht/market-platform/backend/internal/fno"
	"github.com/utkrusht/market-platform/backend/internal/market"
	"github.com/utkrusht/market-platform/backend/internal/platform"
)

const (
	masterRefreshEvery = time.Hour
	ladderPublishEvery = 30 * time.Second
	fnoSignalCooldown  = 30 * time.Minute
)

// fnoState is everything the engine needs to understand derivative ticks.
type fnoState struct {
	master *fno.Master
	ctx    *fno.Context
	ladder *fno.Ladder
	cfg    fno.BuildupConfig
}

func newFnoState() *fnoState {
	return &fnoState{
		master: fno.NewMaster(),
		ctx:    fno.NewContext(),
		ladder: fno.NewLadder(),
		cfg:    fno.DefaultBuildupConfig(),
	}
}

// handleFno enriches a tick's metrics with F&O words when the tick is for a
// known contract, feeds the ladder totals, and scores open-interest buildup.
// Every tick is also offered as a possible underlying price.
func (e *Engine) handleFno(ctx context.Context, q *market.Quote, st *rollingState, metrics map[string]float64) {
	e.fno.ctx.Observe(q)
	if !q.Exchange.IsDerivative() {
		return
	}
	info, ok := e.fno.master.Get(q.Instrument)
	if !ok {
		return
	}

	now := time.Now()
	snap := e.fno.ctx.Snapshot(q, info, e.oiBaseline(ctx, st, q, now), now)
	for k, v := range snap.Metrics() {
		metrics[k] = v
	}
	e.fno.ladder.Observe(info, q.OI)

	if res, ok := fno.Buildup(snap, e.fno.cfg); ok {
		e.emitFnoSignal(ctx, snap, res)
	}
}

// oiBaseline returns the contract's first open interest of the IST day.
// It is stored in Redis so a restart mid-session keeps the same baseline;
// when the engine first sees a contract late in the day, the baseline is
// that moment's reading, not the previous close (Kite does not send one).
func (e *Engine) oiBaseline(ctx context.Context, st *rollingState, q *market.Quote, now time.Time) int64 {
	if q.OI <= 0 {
		return 0
	}
	day := fno.TradingDay(now)
	if st.oiBaseDay == day && st.oiBase > 0 {
		return st.oiBase
	}
	key := platform.KeyOIBase(q.Instrument, day)
	e.rdb.SetNX(ctx, key, q.OI, 36*time.Hour)
	base, err := e.rdb.Get(ctx, key).Int64()
	if err != nil || base <= 0 {
		base = q.OI
	}
	st.oiBase, st.oiBaseDay = base, day
	return base
}

func (e *Engine) emitFnoSignal(ctx context.Context, s fno.Snapshot, r *fno.BuildupResult) {
	ok, err := e.rdb.SetNX(ctx, platform.KeyFnoCooldown(s.Symbol, r.Type), 1, fnoSignalCooldown).Result()
	if err != nil {
		e.log.Error("fno cooldown check failed", "err", err)
		return
	}
	if !ok {
		return
	}

	reasons, _ := json.Marshal(r.Reasons)
	metrics, _ := json.Marshal(s.Metrics())
	_, err = e.db.Exec(ctx, `
		insert into fno_signals
		  (instrument_id, symbol, underlying, kind, signal_type, bias, score, price, reasons_json, metrics_json)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		s.ID, s.Symbol, s.Underlying, s.Kind, r.Type, r.Bias, r.Score, s.Price, reasons, metrics)
	if err != nil {
		e.log.Error("fno signal insert failed", "symbol", s.Symbol, "err", err)
		e.rdb.Del(ctx, platform.KeyFnoCooldown(s.Symbol, r.Type)) // retry on the next tick
		return
	}
	e.log.Info("fno signal", "symbol", s.Symbol, "type", r.Type, "bias", r.Bias, "score", int(r.Score))
}

// refreshMasterLoop reloads the contract master so new expiries appear and
// dead ones drop out without a restart.
func (e *Engine) refreshMasterLoop(ctx context.Context) {
	t := time.NewTicker(masterRefreshEvery)
	defer t.Stop()
	for {
		infos, err := fno.LoadInfos(ctx, e.db, nil, nil)
		if err != nil {
			e.log.Error("contract master load failed", "err", err)
		} else {
			e.fno.master.Set(infos)
			e.log.Info("contract master loaded", "contracts", len(infos))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// publishLadderLoop writes the ladder summaries to Redis for the api to
// serve. Each underlying's key expires on its own, so a stopped feed does
// not leave stale numbers looking current.
func (e *Engine) publishLadderLoop(ctx context.Context) {
	t := time.NewTicker(ladderPublishEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		byUnderlying := map[string][]fno.LadderRead{}
		for _, r := range e.fno.ladder.Reads(time.Now()) {
			byUnderlying[r.Underlying] = append(byUnderlying[r.Underlying], r)
		}
		for u, reads := range byUnderlying {
			payload, err := json.Marshal(reads)
			if err != nil {
				continue
			}
			if err := e.rdb.Set(ctx, platform.KeyLadder(u), payload, 5*time.Minute).Err(); err != nil {
				e.log.Error("ladder publish failed", "underlying", u, "err", err)
			}
		}
	}
}
