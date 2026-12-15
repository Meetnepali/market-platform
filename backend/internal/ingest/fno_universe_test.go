package ingest

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// ladder builds CE+PE contracts for every strike on one expiry.
func ladder(expiry string, from, to, step float64) []Contract {
	var out []Contract
	for k := from; k <= to; k += step {
		for _, kind := range []string{"CE", "PE"} {
			out = append(out, Contract{Kind: kind, Expiry: day(expiry), Strike: k})
		}
	}
	return out
}

func TestSelectContracts_StrikeWindowAndExpiries(t *testing.T) {
	var all []Contract
	all = append(all, ladder("2026-12-17", 24000, 26000, 50)...) // nearest
	all = append(all, ladder("2026-12-24", 24000, 26000, 50)...)
	all = append(all, ladder("2026-12-31", 24000, 26000, 50)...) // 3rd: excluded
	all = append(all,
		Contract{Kind: "FUT", Expiry: day("2026-12-30")},
		Contract{Kind: "FUT", Expiry: day("2027-01-27")})

	rule := WatchRule{Underlying: "NIFTY", Expiries: 2, StrikesEachSide: 10, IncludeFuture: true}
	got := SelectContracts(all, 25020, rule, day("2026-12-15"))

	var fut, opt int
	strikes := map[float64]bool{}
	expiries := map[time.Time]bool{}
	for _, c := range got {
		if c.Kind == "FUT" {
			fut++
			if !c.Expiry.Equal(day("2026-12-30")) {
				t.Errorf("want nearest future, got %v", c.Expiry)
			}
			continue
		}
		opt++
		strikes[c.Strike] = true
		expiries[c.Expiry] = true
	}
	if fut != 1 {
		t.Errorf("futures = %d, want 1", fut)
	}
	if len(expiries) != 2 {
		t.Errorf("expiries = %d, want 2", len(expiries))
	}
	// Nearest strike to 25020 is 25000; ±10 strikes of 50 → 24500..25500 = 21.
	if len(strikes) != 21 || !strikes[24500] || !strikes[25500] || strikes[24450] || strikes[25550] {
		t.Errorf("unexpected strike window (%d strikes)", len(strikes))
	}
	if opt != 2*21*2 {
		t.Errorf("options = %d, want %d", opt, 2*21*2)
	}
}

func TestSelectContracts_SkipsExpired(t *testing.T) {
	all := append(ladder("2026-12-10", 100, 200, 50), ladder("2026-12-17", 100, 200, 50)...)
	got := SelectContracts(all, 150, WatchRule{Expiries: 1, StrikesEachSide: 5}, day("2026-12-15"))
	for _, c := range got {
		if c.Expiry.Before(day("2026-12-15")) {
			t.Fatalf("expired contract selected: %v", c.Expiry)
		}
	}
	if len(got) != 6 {
		t.Errorf("got %d contracts, want 6", len(got))
	}
}

func TestSelectContracts_ExpiryDayStillIncluded(t *testing.T) {
	got := SelectContracts(ladder("2026-12-15", 100, 100, 50), 100,
		WatchRule{Expiries: 1, StrikesEachSide: 1}, time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC))
	if len(got) != 2 {
		t.Errorf("contracts expiring today should still stream, got %d", len(got))
	}
}

func TestSelectContracts_NoSpotReturnsFutureOnly(t *testing.T) {
	all := append(ladder("2026-12-17", 100, 200, 50), Contract{Kind: "FUT", Expiry: day("2026-12-30")})
	got := SelectContracts(all, 0, WatchRule{Expiries: 2, StrikesEachSide: 10, IncludeFuture: true}, day("2026-12-15"))
	if len(got) != 1 || got[0].Kind != "FUT" {
		t.Errorf("want only the future, got %+v", got)
	}
}

func TestSelectContracts_WindowClampsAtLadderEdge(t *testing.T) {
	got := SelectContracts(ladder("2026-12-17", 100, 300, 50), 100,
		WatchRule{Expiries: 1, StrikesEachSide: 2}, day("2026-12-15"))
	strikes := map[float64]bool{}
	for _, c := range got {
		strikes[c.Strike] = true
	}
	if len(strikes) != 3 { // 100,150,200
		t.Errorf("strikes = %d, want 3", len(strikes))
	}
}

func TestSelectContracts_AlsoStreamsTheExpiryAPlanWouldBuy(t *testing.T) {
	// Weekly expiries 2 and 9 days out, then a monthly 16 days out. The two
	// nearest are both under 10 days, so without PlanDays the monthly — the
	// contract a trade plan picks — would have no live price.
	var all []Contract
	all = append(all, ladder("2026-12-17", 84000, 85000, 100)...)
	all = append(all, ladder("2026-12-24", 84000, 85000, 100)...)
	all = append(all, ladder("2026-12-31", 84000, 85000, 100)...)
	today := day("2026-12-15")

	expiriesOf := func(cs []Contract) map[string]bool {
		m := map[string]bool{}
		for _, c := range cs {
			m[c.Expiry.Format("2006-01-02")] = true
		}
		return m
	}

	without := expiriesOf(SelectContracts(all, 84460, WatchRule{Expiries: 2, StrikesEachSide: 3}, today))
	if len(without) != 2 || without["2026-12-31"] {
		t.Fatalf("baseline should be the two nearest only: %v", without)
	}
	with := expiriesOf(SelectContracts(all, 84460, WatchRule{Expiries: 2, StrikesEachSide: 3, PlanDays: 10}, today))
	if len(with) != 3 || !with["2026-12-31"] {
		t.Fatalf("plan expiry missing: %v", with)
	}

	// Already covered (an expiry in the window has >= PlanDays left): no extra.
	far := append(ladder("2026-12-29", 84000, 85000, 100), ladder("2027-01-05", 84000, 85000, 100)...)
	got := expiriesOf(SelectContracts(far, 84460, WatchRule{Expiries: 2, StrikesEachSide: 3, PlanDays: 10}, today))
	if len(got) != 2 {
		t.Errorf("should not add an expiry when already covered: %v", got)
	}

	// Nothing has enough life: nothing extra to add, and no failure.
	near := ladder("2026-12-17", 84000, 85000, 100)
	if got := expiriesOf(SelectContracts(near, 84460, WatchRule{Expiries: 2, StrikesEachSide: 3, PlanDays: 10}, today)); len(got) != 1 {
		t.Errorf("only one expiry exists: %v", got)
	}
}
