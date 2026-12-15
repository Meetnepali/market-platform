package fno

import (
	"fmt"
	"math"
)

// Signal types: price direction crossed with open-interest direction.
const (
	NewBuyers      = "NEW_BUYERS"      // price up,   OI rising  → up, strongly
	NewSellers     = "NEW_SELLERS"     // price down, OI rising  → down, strongly
	SellersExiting = "SELLERS_EXITING" // price up,   OI falling → up, weakly
	BuyersExiting  = "BUYERS_EXITING"  // price down, OI falling → down, weakly
)

// BuildupConfig holds every threshold of the open-interest model.
type BuildupConfig struct {
	MinOIChangePct    float64 // below this OI move is noise
	MinPriceChangePct float64 // below this price move is noise
	MinDaysToExpiry   int     // the final days distort everything
	MinOI             int64   // skip contracts nobody is holding
	MaxSpreadPct      float64 // skip thin strikes whose bid/ask are far apart
	MinScore          float64 // only emit signals at or above this
}

func DefaultBuildupConfig() BuildupConfig {
	return BuildupConfig{
		MinOIChangePct:    3,
		MinPriceChangePct: 0.5,
		MinDaysToExpiry:   3,
		MinOI:             5000,
		MaxSpreadPct:      10,
		MinScore:          50,
	}
}

// BuildupResult is one scored read of a contract.
type BuildupResult struct {
	Type    string // NEW_BUYERS | NEW_SELLERS | SELLERS_EXITING | BUYERS_EXITING
	Bias    string // BULLISH | BEARISH — the view on the underlying
	Score   float64
	Reasons []string
}

// Buildup reads a contract's price against its open interest. Returns
// (nil, false) when a gate fails, nothing is decisive enough, or the
// score is below the configured floor.
//
// The OI move is measured against the contract's own first reading of
// the day, never against another strike or another expiry.
func Buildup(s Snapshot, cfg BuildupConfig) (*BuildupResult, bool) {
	if !s.HasOIChange {
		return nil, false // no baseline yet: cannot tell money in from money out
	}
	if s.DaysToExpiry < cfg.MinDaysToExpiry || s.OI < cfg.MinOI {
		return nil, false
	}
	if s.HasSpread && s.SpreadPct > cfg.MaxSpreadPct {
		return nil, false // no real price on a thin strike
	}
	if math.Abs(s.PriceChgPct) < cfg.MinPriceChangePct || math.Abs(s.OIChangePct) < cfg.MinOIChangePct {
		return nil, false
	}

	up, rising := s.PriceChgPct > 0, s.OIChangePct > 0
	var typ, what string
	var conviction float64
	switch {
	case up && rising:
		typ, what, conviction = NewBuyers, "Fresh buyers", 1.0
	case !up && rising:
		typ, what, conviction = NewSellers, "Fresh sellers", 1.0
	case up && !rising:
		typ, what, conviction = SellersExiting, "Sellers buying their way out", 0.6
	default:
		typ, what, conviction = BuyersExiting, "Buyers giving up", 0.6
	}

	// The read is about the underlying. A put gains value when the
	// underlying falls, so its price direction is flipped.
	bullish := up
	if s.Kind == "PE" {
		bullish = !up
	}
	bias := "BEARISH"
	if bullish {
		bias = "BULLISH"
	}

	agree := agreesWithUnderlying(s)
	score := conviction * (clamp01(math.Abs(s.PriceChgPct)/3)*30 +
		clamp01(math.Abs(s.OIChangePct)/15)*35 +
		clamp01(float64(s.DaysToExpiry)/20)*15 +
		agree*20)
	if score < cfg.MinScore {
		return nil, false
	}

	dir := "rise"
	if !up {
		dir = "fall"
	}
	oiDir := "up"
	if !rising {
		oiDir = "down"
	}
	reasons := []string{
		fmt.Sprintf("%s: holdings %s %.0f%% on a %.1f%% %s, %d days left",
			what, oiDir, math.Abs(s.OIChangePct), math.Abs(s.PriceChgPct), dir, s.DaysToExpiry),
	}
	if s.HasUnderlying {
		switch {
		case agree == 1:
			reasons = append(reasons, fmt.Sprintf("%s itself agrees, %+.1f%% today", s.Underlying, s.UnderlyingChgPct))
		case agree == 0:
			reasons = append(reasons, fmt.Sprintf("But %s moved %+.1f%%, the other way", s.Underlying, s.UnderlyingChgPct))
		}
	}
	if conviction < 1 {
		reasons = append(reasons, "Positions closing, not new money: a weaker read")
	}

	return &BuildupResult{Type: typ, Bias: bias, Score: score, Reasons: reasons}, true
}

// agreesWithUnderlying is 1 when the contract's price move is the one the
// underlying's move would cause, 0 when it is the opposite, and 0.5 when
// the underlying is flat or unknown.
func agreesWithUnderlying(s Snapshot) float64 {
	if !s.HasUnderlying || math.Abs(s.UnderlyingChgPct) < 0.05 {
		return 0.5
	}
	expectUp := s.UnderlyingChgPct > 0
	if s.Kind == "PE" {
		expectUp = !expectUp
	}
	if (s.PriceChgPct > 0) == expectUp {
		return 1
	}
	return 0
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }
