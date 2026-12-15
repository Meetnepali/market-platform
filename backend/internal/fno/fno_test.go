package fno

import (
	"math"
	"testing"
	"time"

	"github.com/utkrusht/market-platform/backend/internal/market"
)

// 10:00 IST on 15 Dec 2026.
var now = time.Date(2026, 12, 15, 10, 0, 0, 0, ist)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestDaysToExpiry(t *testing.T) {
	cases := map[string]int{"2026-12-15": 0, "2026-12-16": 1, "2026-12-29": 14, "2026-12-14": -1}
	for exp, want := range cases {
		if got := DaysToExpiry(d(exp), now); got != want {
			t.Errorf("%s: got %d want %d", exp, got, want)
		}
	}
	// 23:30 UTC on the 14th is already the 15th in India.
	late := time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC)
	if got := DaysToExpiry(d("2026-12-15"), late); got != 0 {
		t.Errorf("IST rollover: got %d want 0", got)
	}
}

func TestMoneyness(t *testing.T) {
	call := Snapshot{Info: Info{Kind: "CE", Strike: 100}, Spot: 105}
	if m, ok := call.Moneyness(); !ok || !near(m, 5) {
		t.Errorf("ITM call: %v %v", m, ok)
	}
	put := Snapshot{Info: Info{Kind: "PE", Strike: 100}, Spot: 105}
	if m, ok := put.Moneyness(); !ok || !near(m, -5) {
		t.Errorf("OTM put: %v %v", m, ok)
	}
	if _, ok := (Snapshot{Info: Info{Kind: "FUT"}, Spot: 100}).Moneyness(); ok {
		t.Error("futures have no moneyness")
	}
	if _, ok := (Snapshot{Info: Info{Kind: "CE", Strike: 100}}).Moneyness(); ok {
		t.Error("no spot, no moneyness")
	}
}

func TestContextJoinsUnderlying(t *testing.T) {
	c := NewContext()
	// Index streams as "NIFTY 50"; the option is filed under "NIFTY".
	c.Observe(&market.Quote{Instrument: "NIFTY 50", Exchange: market.NSE, LTP: 25100, PrevClose: 25000})
	info := Info{Symbol: "NIFTY26DEC25000CE", Underlying: "NIFTY", Kind: "CE", Strike: 25000, Expiry: d("2026-12-29")}
	q := &market.Quote{Instrument: info.Symbol, Exchange: market.NFO, LTP: 220, PrevClose: 200, OI: 1100, Bid: 219, Ask: 221}

	s := c.Snapshot(q, info, 1000, now)
	if !s.HasUnderlying || s.Spot != 25100 || !near(s.UnderlyingChgPct, 0.4) {
		t.Errorf("underlying join: %+v", s)
	}
	if s.DaysToExpiry != 14 || !near(s.PriceChgPct, 10) || !near(s.OIChangePct, 10) {
		t.Errorf("metrics: %+v", s)
	}
	m := s.Metrics()
	for k, want := range map[string]float64{
		"days_to_expiry": 14, "oi": 1100, "oi_change_percent": 10,
		"premium_change_percent": 10, "underlying_change_percent": 0.4, "moneyness_pct": 0.4,
	} {
		if !near(m[k], want) {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
}

func TestContextIgnoresDerivativeTicksAsSpot(t *testing.T) {
	c := NewContext()
	c.Observe(&market.Quote{Instrument: "NIFTY", Exchange: market.NFO, LTP: 1})
	s := c.Snapshot(&market.Quote{LTP: 1}, Info{Underlying: "NIFTY", Expiry: d("2026-12-29")}, 0, now)
	if s.HasUnderlying {
		t.Error("a derivative tick must not stand in for the underlying")
	}
}

func TestMetricsOmitUnknowns(t *testing.T) {
	m := Snapshot{Info: Info{Kind: "FUT"}, DaysToExpiry: 5}.Metrics()
	if len(m) != 1 || m["days_to_expiry"] != 5 {
		t.Errorf("unknowns must be omitted so rules wait: %v", m)
	}
}

func snap(kind string, price, oi, und float64) Snapshot {
	return Snapshot{
		Info: Info{Kind: kind, Underlying: "NIFTY"}, DaysToExpiry: 14, OI: 50000,
		PriceChgPct: price, OIChangePct: oi, HasOIChange: true,
		UnderlyingChgPct: und, HasUnderlying: true,
	}
}

func TestBuildupFourSituations(t *testing.T) {
	cfg := DefaultBuildupConfig()
	cfg.MinScore = 0
	cases := []struct {
		name      string
		price, oi float64
		wantType  string
		wantBias  string
	}{
		{"new buyers", 2, 10, NewBuyers, "BULLISH"},
		{"new sellers", -2, 10, NewSellers, "BEARISH"},
		{"sellers exiting", 2, -10, SellersExiting, "BULLISH"},
		{"buyers exiting", -2, -10, BuyersExiting, "BEARISH"},
	}
	for _, c := range cases {
		r, ok := Buildup(snap("FUT", c.price, c.oi, c.price), cfg)
		if !ok || r.Type != c.wantType || r.Bias != c.wantBias {
			t.Errorf("%s: %+v ok=%v", c.name, r, ok)
		}
	}
}

func TestBuildupPutBiasIsFlipped(t *testing.T) {
	cfg := DefaultBuildupConfig()
	cfg.MinScore = 0
	// Put premium rising on rising OI = new put buyers = bearish underlying.
	r, ok := Buildup(snap("PE", 2, 10, -1), cfg)
	if !ok || r.Type != NewBuyers || r.Bias != "BEARISH" {
		t.Errorf("%+v ok=%v", r, ok)
	}
}

func TestBuildupScoreByHand(t *testing.T) {
	cfg := DefaultBuildupConfig()
	// price 1.8% → 0.6*30=18 ; OI 12% → 0.8*35=28 ; 14d → 0.7*15=10.5 ;
	// underlying agrees → 1*20 ; total 76.5, full conviction.
	r, ok := Buildup(snap("FUT", 1.8, 12, 0.5), cfg)
	if !ok || !near(r.Score, 76.5) {
		t.Fatalf("score = %v ok=%v", r, ok)
	}
	// Same move but positions closing: conviction 0.6 → 45.9, which the
	// default floor of 50 rightly drops; with the floor off it is scored.
	if _, ok := Buildup(snap("FUT", 1.8, -12, 0.5), cfg); ok {
		t.Error("a weak exit read should fall below the default floor")
	}
	cfg.MinScore = 0
	r, ok = Buildup(snap("FUT", 1.8, -12, 0.5), cfg)
	if !ok || !near(r.Score, 76.5*0.6) {
		t.Fatalf("exit score = %v ok=%v", r, ok)
	}
}

func TestBuildupGates(t *testing.T) {
	cfg := DefaultBuildupConfig()
	cfg.MinScore = 0
	base := snap("FUT", 2, 10, 1)
	mutate := map[string]func(*Snapshot){
		"final days":     func(s *Snapshot) { s.DaysToExpiry = 2 },
		"thinly held":    func(s *Snapshot) { s.OI = 100 },
		"wide spread":    func(s *Snapshot) { s.HasSpread, s.SpreadPct = true, 40 },
		"flat price":     func(s *Snapshot) { s.PriceChgPct = 0.1 },
		"flat OI":        func(s *Snapshot) { s.OIChangePct = 1 },
		"no OI baseline": func(s *Snapshot) { s.HasOIChange = false },
	}
	for name, f := range mutate {
		s := base
		f(&s)
		if _, ok := Buildup(s, cfg); ok {
			t.Errorf("%s should be gated", name)
		}
	}
	if _, ok := Buildup(base, cfg); !ok {
		t.Error("baseline snapshot should pass")
	}
}

func TestBuildupMinScoreAndDisagreement(t *testing.T) {
	cfg := DefaultBuildupConfig()
	// Underlying moves the opposite way to what this call implies.
	s := snap("CE", 0.6, 3.5, -1.5)
	if a := agreesWithUnderlying(s); a != 0 {
		t.Errorf("agreement = %v, want 0", a)
	}
	if _, ok := Buildup(s, cfg); ok {
		t.Error("weak, disagreeing read should fall below the score floor")
	}
}

func TestLadder(t *testing.T) {
	l := NewLadder()
	exp := d("2026-12-29")
	l.Observe(Info{Underlying: "NIFTY", Kind: "CE", Strike: 25000, Expiry: exp}, 100)
	l.Observe(Info{Underlying: "NIFTY", Kind: "CE", Strike: 25100, Expiry: exp}, 300)
	l.Observe(Info{Underlying: "NIFTY", Kind: "PE", Strike: 25000, Expiry: exp}, 600)
	l.Observe(Info{Underlying: "NIFTY", Kind: "PE", Strike: 25000, Expiry: exp}, 800) // latest wins
	l.Observe(Info{Underlying: "NIFTY", Kind: "FUT", Expiry: exp}, 999)               // ignored
	l.Observe(Info{Underlying: "NIFTY", Kind: "CE", Strike: 24900, Expiry: exp}, 0)   // ignored

	reads := l.Reads(now)
	if len(reads) != 1 {
		t.Fatalf("reads = %d", len(reads))
	}
	r := reads[0]
	if r.CallOI != 400 || r.PutOI != 800 || !near(r.PutCallRatio, 2) {
		t.Errorf("totals: %+v", r)
	}
	if r.MaxCallStrike != 25100 || r.MaxPutStrike != 25000 || r.Strikes != 2 {
		t.Errorf("pile-ups: %+v", r)
	}
}

func TestPickCall(t *testing.T) {
	mk := func(exp string, strike float64) Info {
		return Info{Symbol: exp, Kind: "CE", Strike: strike, Expiry: d(exp), LotSize: 500}
	}
	contracts := []Info{
		mk("2026-12-22", 1500), // 7 days: too close
		mk("2026-12-29", 1480), mk("2026-12-29", 1520), mk("2026-12-29", 1500),
		mk("2027-01-26", 1500),
		{Kind: "PE", Strike: 1500, Expiry: d("2026-12-29")},
	}
	got, ok := PickCall(contracts, 1498, now, MinIdeaDays)
	if !ok || !got.Expiry.Equal(d("2026-12-29")) || got.Strike != 1500 {
		t.Errorf("got %+v ok=%v", got, ok)
	}
	// Exactly between two strikes → the lower (in the money) one.
	got, _ = PickCall(contracts, 1500, now, MinIdeaDays)
	if got.Strike != 1500 {
		t.Errorf("at the money: %+v", got)
	}
	if _, ok := PickCall(contracts, 1498, now, 60); ok {
		t.Error("nothing has 60 days left")
	}
	if _, ok := PickCall(contracts, 0, now, MinIdeaDays); ok {
		t.Error("no spot, no pick")
	}
}

func TestNewIdeaCost(t *testing.T) {
	c := Info{Symbol: "RELIANCE26DEC1500CE", Kind: "CE", Strike: 1500, Expiry: d("2026-12-29"), LotSize: 500}
	priced := NewIdea(c, 32.5, now)
	if !priced.Priced || !near(priced.CostPerLot, 16250) || priced.DaysToExpiry != 14 {
		t.Errorf("%+v", priced)
	}
	unpriced := NewIdea(c, 0, now)
	if unpriced.Priced || unpriced.CostPerLot != 0 || unpriced.Note == "" {
		t.Errorf("%+v", unpriced)
	}
}

func TestBuildPlan_BullishWithOIWall(t *testing.T) {
	in := PlanInput{
		Underlying: "NIFTY", Bullish: true, Spot: 25000, Entry: 150, Now: now,
		Contract: Info{Symbol: "NIFTY26DEC25000CE", Kind: "CE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65},
		Ladder:   &LadderRead{MaxCallStrike: 25200, MaxPutStrike: 24800},
	}
	p := BuildPlan(in, DefaultPlanConfig())
	// delta 0.5, move 200 → target premium 250; stop 150×0.7=105.
	checks := map[string][2]float64{
		"cost/lot":   {p.CostPerLot, 9750},
		"breakeven":  {p.BreakevenAtExpiry, 25150},
		"breakeven%": {p.BreakevenMovePct, 0.6},
		"target":     {p.TargetUnderlying, 25200},
		"targetPrem": {p.TargetPremium, 250},
		"profit/lot": {p.ProfitPerLot, 6500},
		"return%":    {p.ReturnAtTargetPc, 66.67},
		"stop":       {p.StopPremium, 105},
		"loss/lot":   {p.LossPerLot, 2925},
		"rewardRisk": {p.RewardRisk, 2.22},
	}
	for name, c := range checks {
		if !near(c[0], c[1]) {
			t.Errorf("%s = %v, want %v", name, c[0], c[1])
		}
	}
	if p.Verdict != "TAKE" || !p.Priced || p.Bias != "BULLISH" {
		t.Errorf("verdict/priced/bias: %+v", p)
	}
}

func TestBuildPlan_BearishUsesPutWall(t *testing.T) {
	in := PlanInput{
		Underlying: "NIFTY", Bullish: false, Spot: 25000, Entry: 140, Now: now,
		Contract: Info{Symbol: "NIFTY26DEC25000PE", Kind: "PE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65},
		Ladder:   &LadderRead{MaxCallStrike: 25200, MaxPutStrike: 24800},
	}
	p := BuildPlan(in, DefaultPlanConfig())
	if !near(p.TargetUnderlying, 24800) || !near(p.TargetPremium, 240) || !near(p.ProfitPerLot, 6500) {
		t.Errorf("target side wrong: %+v", p)
	}
	if !near(p.BreakevenAtExpiry, 24860) || !near(p.LossPerLot, 2730) || !near(p.RewardRisk, 2.38) {
		t.Errorf("put maths wrong: %+v", p)
	}
	// Put loses 42 at delta 0.5 → the underlying rises 84 to hit the stop.
	if !near(p.StopUnderlying, 25084) {
		t.Errorf("put stop level = %v, want 25084", p.StopUnderlying)
	}
}

func TestBuildPlan_FallsBackToPercentMove(t *testing.T) {
	base := PlanInput{
		Underlying: "NIFTY", Bullish: true, Spot: 25000, Entry: 150, Now: now,
		Contract: Info{Kind: "CE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65},
	}
	p := BuildPlan(base, DefaultPlanConfig()) // no ladder: 1% = 250 points
	if !near(p.TargetUnderlying, 25250) || !near(p.TargetPremium, 275) {
		t.Errorf("no ladder: %+v", p)
	}
	// A wall only 0.08% away is too close to be a target.
	base.Ladder = &LadderRead{MaxCallStrike: 25020}
	if p := BuildPlan(base, DefaultPlanConfig()); !near(p.TargetUnderlying, 25250) {
		t.Errorf("too-close wall used: %v", p.TargetUnderlying)
	}
	// A wall on the wrong side of spot is ignored.
	base.Ladder = &LadderRead{MaxCallStrike: 24800}
	if p := BuildPlan(base, DefaultPlanConfig()); !near(p.TargetUnderlying, 25250) {
		t.Errorf("behind-spot wall used: %v", p.TargetUnderlying)
	}
}

func TestBuildPlan_SkipsPoorRewardAndUnpriced(t *testing.T) {
	// Expensive option: gains 0.5 × 250 = 125 on 400 risked 120 → 1.04x.
	p := BuildPlan(PlanInput{
		Underlying: "NIFTY", Bullish: true, Spot: 25000, Entry: 400, Now: now,
		Contract: Info{Kind: "CE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65},
	}, DefaultPlanConfig())
	if p.Verdict != "SKIP" || !near(p.RewardRisk, 1.04) {
		t.Errorf("poor reward should skip: %+v", p)
	}
	u := BuildPlan(PlanInput{Underlying: "NIFTY", Bullish: true, Spot: 25000, Now: now,
		Contract: Info{Symbol: "X", Kind: "CE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65}}, DefaultPlanConfig())
	if u.Priced || u.Verdict != "SKIP" || u.CostPerLot != 0 {
		t.Errorf("unpriced plan: %+v", u)
	}
	// Still gives the chart a direction: 1% target (250) and a stop sized so
	// the trade would clear 1.5x: 25000 - 250/1.5.
	if !near(u.TargetUnderlying, 25250) || !near(u.StopUnderlying, 24833.33) {
		t.Errorf("levels-only plan: target %v stop %v", u.TargetUnderlying, u.StopUnderlying)
	}
	// With no spot at all there is nothing to draw.
	if n := BuildPlan(PlanInput{Underlying: "NIFTY", Bullish: true, Now: now,
		Contract: Info{Kind: "CE", Strike: 25000, Expiry: d("2026-12-29"), LotSize: 65}}, DefaultPlanConfig()); n.TargetUnderlying != 0 || n.Verdict != "SKIP" {
		t.Errorf("no-spot plan: %+v", n)
	}
}

func TestBuildPlan_ITMOptionUsesHigherDelta(t *testing.T) {
	// (25000-24500)/24500 = 2.0408% in the money → delta 0.5+0.2041 = 0.7041;
	// target 250 points away → 600 + 0.7041×250 = 776.02.
	p := BuildPlan(PlanInput{
		Underlying: "NIFTY", Bullish: true, Spot: 25000, Entry: 600, Now: now,
		Contract: Info{Kind: "CE", Strike: 24500, Expiry: d("2026-12-29"), LotSize: 65},
	}, DefaultPlanConfig())
	if math.Abs(p.TargetPremium-776.02) > 0.006 {
		t.Errorf("target premium = %v", p.TargetPremium)
	}
}

func TestPickOptionPut(t *testing.T) {
	cs := []Info{
		{Kind: "CE", Strike: 100, Expiry: d("2026-12-29")},
		{Symbol: "P", Kind: "PE", Strike: 100, Expiry: d("2026-12-29")},
	}
	got, ok := PickOption(cs, "PE", 100, now, MinIdeaDays)
	if !ok || got.Symbol != "P" {
		t.Errorf("%+v ok=%v", got, ok)
	}
}
