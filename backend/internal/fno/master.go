// Package fno holds everything F&O-specific that sits between the raw
// tick stream and the user: the contract master, the join of a contract
// to its underlying, open-interest scoring, ladder-wide totals, and the
// option idea attached to a buy-scan pick.
package fno

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Info is one row of the contract master: the facts about a contract that
// never change during its life.
type Info struct {
	ID         int64
	Symbol     string
	Underlying string
	Kind       string // FUT | CE | PE
	Expiry     time.Time
	Strike     float64
	LotSize    int
}

// Master is an in-memory copy of the contract master, read once and
// refreshed periodically so the tick path never touches the database.
type Master struct {
	mu sync.RWMutex
	by map[string]Info
}

func NewMaster() *Master { return &Master{by: map[string]Info{}} }

func (m *Master) Set(infos []Info) {
	by := make(map[string]Info, len(infos))
	for _, in := range infos {
		by[in.Symbol] = in
	}
	m.mu.Lock()
	m.by = by
	m.mu.Unlock()
}

func (m *Master) Get(symbol string) (Info, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	in, ok := m.by[symbol]
	return in, ok
}

func (m *Master) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.by)
}

// LoadInfos reads live (not yet expired) derivative contracts. With no
// underlyings it loads all of them; kinds restricts to e.g. {"CE"}.
func LoadInfos(ctx context.Context, db *pgxpool.Pool, underlyings []string, kinds []string) ([]Info, error) {
	if len(kinds) == 0 {
		kinds = []string{"FUT", "CE", "PE"}
	}
	rows, err := db.Query(ctx, `
		select id, symbol, underlying, kind, expiry, coalesce(strike, 0), coalesce(lot_size, 0)
		from instruments
		where active and kind = any($1) and expiry >= (now() at time zone 'Asia/Kolkata')::date
		  and underlying is not null
		  and (coalesce(cardinality($2::text[]), 0) = 0 or underlying = any($2))`, kinds, underlyings)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Info
	for rows.Next() {
		var in Info
		if err := rows.Scan(&in.ID, &in.Symbol, &in.Underlying, &in.Kind, &in.Expiry, &in.Strike, &in.LotSize); err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}
