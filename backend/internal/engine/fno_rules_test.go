package engine

import (
	"encoding/json"
	"testing"
)

func TestRuleAcceptsFnoWords(t *testing.T) {
	raw := json.RawMessage(`{
		"name": "OI buildup near the money",
		"signal_type": "BUY",
		"all": [
			{"metric": "days_to_expiry", "op": ">=", "value": 5},
			{"metric": "oi_change_percent", "op": ">", "value": 5},
			{"metric": "moneyness_pct", "op": ">", "value": -2},
			{"metric": "premium_change_percent", "op": ">", "value": 1},
			{"metric": "underlying_change_percent", "op": ">", "value": 0},
			{"metric": "oi", "op": ">", "value": 10000}
		]}`)
	r, err := ParseRule(raw)
	if err != nil {
		t.Fatalf("F&O rule rejected: %v", err)
	}
	ok := map[string]float64{"days_to_expiry": 9, "oi_change_percent": 8, "moneyness_pct": 0.5,
		"premium_change_percent": 2, "underlying_change_percent": 0.3, "oi": 50000}
	if !r.Eval(ok) {
		t.Error("rule should match")
	}
	// A share has none of these words, so the rule quietly waits.
	if r.Eval(map[string]float64{"ltp": 100}) {
		t.Error("rule must not match when F&O metrics are absent")
	}
}

func TestRuleStillRejectsUnknownWords(t *testing.T) {
	_, err := ParseRule(json.RawMessage(`{"signal_type":"X","all":[{"metric":"delta","op":">","value":0.5}]}`))
	if err == nil {
		t.Error("unknown metric must be rejected")
	}
}
