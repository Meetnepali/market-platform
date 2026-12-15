package market

// SpotRef maps an F&O underlying name to the instrument that carries its
// live price. Options are filed under "NIFTY" but the index streams as
// "NIFTY 50"; stocks use the same name in both places. This is the single
// place that translation lives.
func SpotRef(underlying string) (Exchange, string) {
	switch underlying {
	case "NIFTY":
		return NSE, "NIFTY 50"
	case "BANKNIFTY":
		return NSE, "NIFTY BANK"
	case "FINNIFTY":
		return NSE, "NIFTY FIN SERVICE"
	case "SENSEX":
		return BSE, "SENSEX"
	}
	return NSE, underlying
}

// IsDerivative reports whether the exchange carries futures/options.
func (e Exchange) IsDerivative() bool { return e == NFO || e == BFO }

// DerivExchange is the derivative segment an underlying's contracts trade
// on: BSE index products on BFO, everything else on NFO.
func DerivExchange(underlying string) Exchange {
	switch underlying {
	case "SENSEX", "BANKEX":
		return BFO
	}
	return NFO
}
