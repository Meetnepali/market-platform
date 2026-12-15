package fno

import (
	"fmt"
	"math"
	"time"
)

// PlanConfig holds the assumptions behind a trade plan. They are
// deliberately few and visible: every number the plan shows follows from
// these plus the live prices.
type PlanConfig struct {
	TargetMovePct float64 // underlying move to aim for when no open-interest wall is usable
	MinWallPct    float64 // an OI wall closer than this to spot is ignored as a target
	MaxWallPct    float64 // ...and one further than this is too far to count on
	StopLossPct   float64 // exit when the option's price has fallen this % from entry
	MinRewardRisk float64 // below this the plan says skip
	MinDays       int     // never suggest a contract with less life than this
	ATMDelta      float64 // how much an at-the-money option gains per 1 point of underlying
}

func DefaultPlanConfig() PlanConfig {
	return PlanConfig{
		TargetMovePct: 1.0,
		MinWallPct:    0.2,
		MaxWallPct:    5,
		StopLossPct:   30,
		MinRewardRisk: 1.5,
		MinDays:       MinIdeaDays,
		ATMDelta:      0.5,
	}
}

// PlanInput is everything a plan is built from.
type PlanInput struct {
	Underlying string
	Bullish    bool    // true: buy a call; false: buy a put
	Spot       float64 // live underlying price
	Contract   Info    // the option to buy
	Entry      float64 // live price to pay per unit (ask, else last); 0 = no live price
	Ladder     *LadderRead
	Now        time.Time
}

// Plan is a buy-side option trade worked through to rupees: what to buy,
// what it costs, where it makes money, and what it risks.
type Plan struct {
	Underlying string  `json:"underlying"`
	Bias       string  `json:"bias"`
	Spot       float64 `json:"spot"`

	Contract     string  `json:"contract"`
	Kind         string  `json:"kind"`
	Strike       float64 `json:"strike"`
	Expiry       string  `json:"expiry"`
	DaysToExpiry int     `json:"days_to_expiry"`
	LotSize      int     `json:"lot_size"`

	Priced bool `json:"priced"` // false without a live option price; the rest is then zero

	Entry      float64 `json:"entry"`        // price per unit
	CostPerLot float64 `json:"cost_per_lot"` // entry × lot: the most you can lose

	BreakevenAtExpiry float64 `json:"breakeven_at_expiry"` // underlying level where holding to expiry stops losing
	BreakevenMovePct  float64 `json:"breakeven_move_pct"`  // move from spot needed to get there

	TargetUnderlying float64 `json:"target_underlying"`
	TargetSource     string  `json:"target_source"`
	TargetPremium    float64 `json:"target_premium"`   // estimated option price at the target
	ProfitPerLot     float64 `json:"profit_per_lot"`   // at the target
	ReturnAtTargetPc float64 `json:"return_at_target"` // % gain on the money put in

	StopPremium    float64 `json:"stop_premium"`    // exit if the option falls to this
	StopUnderlying float64 `json:"stop_underlying"` // the underlying level where that happens
	LossPerLot     float64 `json:"loss_per_lot"`    // at the stop
	RewardRisk     float64 `json:"reward_risk"`

	Verdict string   `json:"verdict"` // TAKE | SKIP
	Reasons []string `json:"reasons"`
	Caveat  string   `json:"caveat"`
}

// BuildPlan works a buy-side option trade through to rupees.
//
// The target is the nearest open-interest wall in the direction of the
// trade (the strike with the most call holdings above spot for a bullish
// trade, the most put holdings below for a bearish one), because that is
// where the other side has the most at stake and price tends to stall. With
// no usable wall it falls back to a plain percentage move.
//
// The option's value at the target is estimated as entry + delta × move,
// floored at intrinsic value. Delta is approximated from how far the
// strike is from spot, and time decay is ignored, so the figure is an
// estimate for a move that happens soon, not a promise.
func BuildPlan(in PlanInput, cfg PlanConfig) Plan {
	c := in.Contract
	p := Plan{
		Underlying: in.Underlying, Spot: in.Spot,
		Contract: c.Symbol, Kind: c.Kind, Strike: c.Strike,
		Expiry:       c.Expiry.Format("2006-01-02"),
		DaysToExpiry: DaysToExpiry(c.Expiry, in.Now),
		LotSize:      c.LotSize,
		Bias:         "BEARISH",
		Caveat:       "Estimates from live prices, ignoring time decay and volatility changes. Not advice; options can lose their whole cost.",
	}
	if in.Bullish {
		p.Bias = "BULLISH"
	}
	if in.Spot <= 0 {
		p.Verdict = "SKIP"
		p.Reasons = []string{"No live price for " + in.Underlying}
		return p
	}

	// Target: nearest usable OI wall, else a plain percentage move. This
	// needs no option price, so the chart can show a direction even when
	// the option itself is not being streamed.
	dir := 1.0
	if !in.Bullish {
		dir = -1
	}
	target, source := in.Spot*(1+dir*cfg.TargetMovePct/100), fmt.Sprintf("a %.1f%% move", cfg.TargetMovePct)
	if in.Ladder != nil {
		wall := in.Ladder.MaxCallStrike // the ceiling traders defend
		name := "call"
		if !in.Bullish {
			wall, name = in.Ladder.MaxPutStrike, "put" // the floor
		}
		dist := (wall - in.Spot) * dir / in.Spot * 100
		if wall > 0 && dist >= cfg.MinWallPct && dist <= cfg.MaxWallPct {
			target, source = wall, fmt.Sprintf("the biggest %s open-interest strike (%.0f)", name, wall)
		}
	}
	p.TargetUnderlying, p.TargetSource = round2(target), source
	move := math.Abs(target - in.Spot)

	if in.Entry <= 0 || c.LotSize <= 0 {
		// Levels only: size the invalidation so the trade would clear the
		// reward-to-risk floor, and say plainly that nothing is priced.
		p.StopUnderlying = round2(in.Spot - dir*move/cfg.MinRewardRisk)
		p.Verdict = "SKIP"
		p.Reasons = []string{
			fmt.Sprintf("No live option price for %s: the Kite feed is needed to price this trade", c.Symbol),
			fmt.Sprintf("Direction and levels only: target %.0f is %s", p.TargetUnderlying, source),
		}
		return p
	}
	p.Priced = true
	p.Entry = in.Entry
	p.CostPerLot = round2(in.Entry * float64(c.LotSize))

	// Breakeven if held to expiry.
	if c.Kind == "CE" {
		p.BreakevenAtExpiry = c.Strike + in.Entry
	} else {
		p.BreakevenAtExpiry = c.Strike - in.Entry
	}
	p.BreakevenMovePct = math.Abs(p.BreakevenAtExpiry-in.Spot) / in.Spot * 100

	// Option value at the target.
	delta := cfg.ATMDelta
	if m := (Snapshot{Info: c, Spot: in.Spot}); true {
		if mn, ok := m.Moneyness(); ok {
			delta = clamp(cfg.ATMDelta+mn*0.1, 0.15, 0.85) // in the money: moves more; out: less
		}
	}
	intrinsic := math.Max(0, (target-c.Strike)*dir)
	p.TargetPremium = round2(math.Max(in.Entry+delta*move, intrinsic))
	p.ProfitPerLot = round2((p.TargetPremium - in.Entry) * float64(c.LotSize))
	p.ReturnAtTargetPc = round2((p.TargetPremium - in.Entry) / in.Entry * 100)

	// Stop on the option's own price.
	p.StopPremium = round2(in.Entry * (1 - cfg.StopLossPct/100))
	p.StopUnderlying = round2(in.Spot - dir*(in.Entry-p.StopPremium)/delta)
	p.LossPerLot = round2((in.Entry - p.StopPremium) * float64(c.LotSize))
	if p.LossPerLot > 0 {
		p.RewardRisk = round2(p.ProfitPerLot / p.LossPerLot)
	}

	p.Reasons = []string{
		fmt.Sprintf("Target %.0f is %s", p.TargetUnderlying, source),
		fmt.Sprintf("Expiry breakeven is %.0f, a %.1f%% move from here", p.BreakevenAtExpiry, p.BreakevenMovePct),
		fmt.Sprintf("%d days left: time decay works against you each day", p.DaysToExpiry),
	}
	p.Verdict = "TAKE"
	if p.RewardRisk < cfg.MinRewardRisk {
		p.Verdict = "SKIP"
		p.Reasons = append([]string{fmt.Sprintf("Reward is only %.1fx the risk (want at least %.1fx)", p.RewardRisk, cfg.MinRewardRisk)}, p.Reasons...)
	}
	return p
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
