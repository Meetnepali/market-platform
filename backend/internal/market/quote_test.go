package market

import (
	"strings"
	"testing"
	"time"
)

func TestValidate_Exchanges(t *testing.T) {
	for _, ex := range []Exchange{NSE, BSE, NFO, BFO} {
		q := Quote{Instrument: "X", Exchange: ex, LTP: 1, EventTime: time.Now()}
		if err := q.Validate(); err != nil {
			t.Errorf("%s rejected: %v", ex, err)
		}
	}
	q := Quote{Instrument: "X", Exchange: "MCX", LTP: 1, EventTime: time.Now()}
	if q.Validate() == nil {
		t.Error("unknown exchange accepted")
	}
}

func TestValidate_NegativeOI(t *testing.T) {
	q := Quote{Instrument: "X", Exchange: NFO, LTP: 1, OI: -5, EventTime: time.Now()}
	if q.Validate() == nil {
		t.Error("negative open interest accepted")
	}
}

func TestQuote_OIRoundTripAndOmittedForShares(t *testing.T) {
	d := Quote{Instrument: "NIFTY25DEC25000CE", Exchange: NFO, LTP: 10, OI: 1200, OIDayHigh: 1500, OIDayLow: 900, EventTime: time.Now()}
	b, _ := d.MarshalBinary()
	var got Quote
	if err := got.UnmarshalBinary(b); err != nil || got.OI != 1200 || got.OIDayHigh != 1500 || got.OIDayLow != 900 {
		t.Fatalf("OI lost in round trip: %+v err=%v", got, err)
	}
	s := Quote{Instrument: "TCS", Exchange: NSE, LTP: 1, EventTime: time.Now()}
	b, _ = s.MarshalBinary()
	if strings.Contains(string(b), `"oi"`) {
		t.Errorf("shares should not carry OI fields: %s", b)
	}
}

func TestSpotRef(t *testing.T) {
	cases := map[string]struct {
		ex  Exchange
		sym string
	}{
		"NIFTY":     {NSE, "NIFTY 50"},
		"BANKNIFTY": {NSE, "NIFTY BANK"},
		"SENSEX":    {BSE, "SENSEX"},
		"RELIANCE":  {NSE, "RELIANCE"},
	}
	for in, want := range cases {
		ex, sym := SpotRef(in)
		if ex != want.ex || sym != want.sym {
			t.Errorf("SpotRef(%q) = %s %q", in, ex, sym)
		}
	}
}
