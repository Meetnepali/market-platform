package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/utkrusht/market-platform/backend/internal/fno"
	"github.com/utkrusht/market-platform/backend/internal/market"
	"github.com/utkrusht/market-platform/backend/internal/platform"
)

// scanPick mirrors one scan_results row for the Buy Signals tab.
type scanPick struct {
	Symbol  string             `json:"symbol"`
	Rank    int                `json:"rank"`
	Score   float64            `json:"score"`
	Close   float64            `json:"close"`
	Reasons []string           `json:"reasons"`
	Metrics map[string]float64 `json:"metrics"`
	// Option is the call that goes with this pick; absent when the stock
	// has no F&O contracts.
	Option *fno.Idea `json:"option,omitempty"`
}

type scanResponse struct {
	ScanDate string     `json:"scan_date"`
	Picks    []scanPick `json:"picks"`
}

// handleLatestScan returns the most recent day's ranked buy picks.
func (s *Server) handleLatestScan(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var scanDate time.Time
	err := s.db.QueryRow(ctx, `select max(scan_date) from scan_results`).Scan(&scanDate)
	if err != nil || scanDate.IsZero() {
		writeJSON(w, http.StatusOK, scanResponse{Picks: []scanPick{}})
		return
	}

	rows, err := s.db.Query(ctx, `
		select symbol, rank, score, close, reasons_json, metrics_json
		from scan_results
		where scan_date = $1
		order by rank`, scanDate)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "query failed")
		return
	}
	defer rows.Close()

	resp := scanResponse{ScanDate: scanDate.Format("2006-01-02"), Picks: []scanPick{}}
	for rows.Next() {
		var p scanPick
		var reasons, metrics []byte
		if err := rows.Scan(&p.Symbol, &p.Rank, &p.Score, &p.Close, &reasons, &metrics); err != nil {
			writeErr(w, http.StatusInternalServerError, "scan failed")
			return
		}
		_ = json.Unmarshal(reasons, &p.Reasons)
		_ = json.Unmarshal(metrics, &p.Metrics)
		resp.Picks = append(resp.Picks, p)
	}
	s.attachOptions(ctx, resp.Picks)
	writeJSON(w, http.StatusOK, resp)
}

// attachOptions pairs each pick with a call option: nearest expiry with
// about ten days left, strike nearest the close, priced from the live
// feed when there is one. A failure here never hides the picks.
func (s *Server) attachOptions(ctx context.Context, picks []scanPick) {
	if len(picks) == 0 {
		return
	}
	symbols := make([]string, len(picks))
	for i, p := range picks {
		symbols[i] = p.Symbol
	}
	infos, err := fno.LoadInfos(ctx, s.db, symbols, []string{"CE"})
	if err != nil {
		s.log.Warn("option lookup failed", "err", err)
		return
	}
	byUnderlying := map[string][]fno.Info{}
	for _, in := range infos {
		byUnderlying[in.Underlying] = append(byUnderlying[in.Underlying], in)
	}

	now := time.Now()
	for i := range picks {
		c, ok := fno.PickCall(byUnderlying[picks[i].Symbol], picks[i].Close, now, fno.MinIdeaDays)
		if !ok {
			continue
		}
		idea := fno.NewIdea(c, s.optionPremium(ctx, c.Symbol), now)
		picks[i].Option = &idea
	}
}

// optionPremium reads a contract's last price from Redis; 0 when it is
// not being streamed.
func (s *Server) optionPremium(ctx context.Context, symbol string) float64 {
	raw, err := s.rdb.Get(ctx, platform.KeyQuote(string(market.NFO), symbol)).Bytes()
	if err != nil {
		return 0
	}
	var q market.Quote
	if q.UnmarshalBinary(raw) != nil {
		return 0
	}
	return q.LTP
}
