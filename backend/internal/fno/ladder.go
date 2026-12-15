package fno

import (
	"sort"
	"sync"
	"time"
)

// LadderRead summarises the open interest across the strikes of one
// underlying-and-expiry pair: how much is riding on upward bets (calls)
// versus downward bets (puts), and where the biggest pile-ups sit.
//
// It only covers the strikes we are watching (a window around the money),
// not the whole ladder, so Strikes is reported for the reader to judge
// how much weight a ratio can bear.
type LadderRead struct {
	Underlying    string    `json:"underlying"`
	Expiry        string    `json:"expiry"`
	CallOI        int64     `json:"call_oi"`
	PutOI         int64     `json:"put_oi"`
	PutCallRatio  float64   `json:"put_call_ratio"`  // puts / calls; 0 when no calls
	MaxCallStrike float64   `json:"max_call_strike"` // biggest call pile-up (a ceiling traders defend)
	MaxPutStrike  float64   `json:"max_put_strike"`  // biggest put pile-up (a floor)
	Strikes       int       `json:"strikes"`         // distinct strikes covered
	UpdatedAt     time.Time `json:"updated_at"`
}

type ladderKey struct {
	underlying string
	expiry     string
}

type legKey struct {
	kind   string
	strike float64
}

// Ladder keeps the latest open interest of every watched option leg,
// filed per underlying-and-expiry rather than per contract.
type Ladder struct {
	mu   sync.Mutex
	legs map[ladderKey]map[legKey]int64
}

func NewLadder() *Ladder { return &Ladder{legs: map[ladderKey]map[legKey]int64{}} }

// Observe records the latest OI for an option contract.
func (l *Ladder) Observe(info Info, oi int64) {
	if (info.Kind != "CE" && info.Kind != "PE") || oi <= 0 {
		return
	}
	k := ladderKey{info.Underlying, info.Expiry.Format("2006-01-02")}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.legs[k] == nil {
		l.legs[k] = map[legKey]int64{}
	}
	l.legs[k][legKey{info.Kind, info.Strike}] = oi
}

// Reads returns one summary per underlying-and-expiry, ordered by
// underlying then expiry.
func (l *Ladder) Reads(now time.Time) []LadderRead {
	l.mu.Lock()
	defer l.mu.Unlock()

	var out []LadderRead
	for k, legs := range l.legs {
		r := LadderRead{Underlying: k.underlying, Expiry: k.expiry, UpdatedAt: now}
		strikes := map[float64]bool{}
		var maxCall, maxPut int64
		for leg, oi := range legs {
			strikes[leg.strike] = true
			if leg.kind == "CE" {
				r.CallOI += oi
				if oi > maxCall {
					maxCall, r.MaxCallStrike = oi, leg.strike
				}
			} else {
				r.PutOI += oi
				if oi > maxPut {
					maxPut, r.MaxPutStrike = oi, leg.strike
				}
			}
		}
		r.Strikes = len(strikes)
		if r.CallOI > 0 {
			r.PutCallRatio = float64(r.PutOI) / float64(r.CallOI)
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Underlying != out[j].Underlying {
			return out[i].Underlying < out[j].Underlying
		}
		return out[i].Expiry < out[j].Expiry
	})
	return out
}
