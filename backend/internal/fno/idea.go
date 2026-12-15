package fno

import (
	"fmt"
	"math"
	"time"
)

// MinIdeaDays is how much life a suggested option should still have, so
// time decay has not started to bite.
const MinIdeaDays = 10

// Idea is the option trade that goes with a buy-scan pick: which contract,
// and what one bundle of it would actually cost.
type Idea struct {
	Symbol       string  `json:"symbol"`
	Kind         string  `json:"kind"`
	Strike       float64 `json:"strike"`
	Expiry       string  `json:"expiry"`
	DaysToExpiry int     `json:"days_to_expiry"`
	LotSize      int     `json:"lot_size"`
	Priced       bool    `json:"priced"`                 // false without a live option price
	Premium      float64 `json:"premium,omitempty"`      // option price per unit
	CostPerLot   float64 `json:"cost_per_lot,omitempty"` // premium × lot size, in rupees
	Note         string  `json:"note,omitempty"`
}

// PickCall chooses the call to pair with a bullish stock pick: the nearest
// expiry with at least minDays left, and the strike closest to spot.
func PickCall(contracts []Info, spot float64, now time.Time, minDays int) (Info, bool) {
	return PickOption(contracts, "CE", spot, now, minDays)
}

// PickOption is PickCall for either side: kind is "CE" (bet on a rise) or
// "PE" (bet on a fall).
func PickOption(contracts []Info, kind string, spot float64, now time.Time, minDays int) (Info, bool) {
	if spot <= 0 {
		return Info{}, false
	}
	var best Info
	found := false
	for _, c := range contracts {
		if c.Kind != kind || c.Strike <= 0 || DaysToExpiry(c.Expiry, now) < minDays {
			continue
		}
		switch {
		case !found,
			c.Expiry.Before(best.Expiry),
			c.Expiry.Equal(best.Expiry) && closer(c.Strike, best.Strike, spot):
			best, found = c, true
		}
	}
	return best, found
}

// closer reports whether strike a is nearer spot than b. A tie goes to the
// lower strike, which is the in-the-money side for a call.
func closer(a, b, spot float64) bool {
	da, db := math.Abs(a-spot), math.Abs(b-spot)
	return da < db || (da == db && a < b)
}

// NewIdea builds the suggestion. premium <= 0 means the live option price
// is unavailable, which is the case on any feed other than paid Kite.
func NewIdea(c Info, premium float64, now time.Time) Idea {
	idea := Idea{
		Symbol:       c.Symbol,
		Kind:         c.Kind,
		Strike:       c.Strike,
		Expiry:       c.Expiry.Format("2006-01-02"),
		DaysToExpiry: DaysToExpiry(c.Expiry, now),
		LotSize:      c.LotSize,
	}
	if premium > 0 && c.LotSize > 0 {
		idea.Priced = true
		idea.Premium = premium
		idea.CostPerLot = math.Round(premium*float64(c.LotSize)*100) / 100
	} else {
		idea.Note = fmt.Sprintf("Live option price needs the Kite feed; one lot is %d units", c.LotSize)
	}
	return idea
}
