package main

import (
	"database/sql"
	"fmt"
	"time"
)

// TrackedSymbol is a row from tracked_symbols.
type TrackedSymbol struct {
	ID       int64  `json:"id"`
	Symbol   string `json:"symbol"`
	Exchange string `json:"exchange"`
	AddedAt  string `json:"added_at"`
}

// DailyPrice is a row from daily_prices.
type DailyPrice struct {
	Symbol    string   `json:"symbol"`
	Date      string   `json:"date"`
	Open      *float64 `json:"open"`
	High      *float64 `json:"high"`
	Low       *float64 `json:"low"`
	Close     *float64 `json:"close"`
	PrevClose *float64 `json:"prev_close"`
	Volume    *int64   `json:"volume"`
	MarketCap *float64 `json:"market_cap"`
	PERatio   *float64 `json:"pe_ratio"`
	PctChange *float64 `json:"pct_change"`
}

// store wraps the database with typed access methods.
type store struct{ db *sql.DB }

func newStore(db *sql.DB) *store { return &store{db} }

// --- tracked_symbols ---

func (s *store) addSymbol(symbol, exchange string) error {
	_, err := s.db.Exec(
		`INSERT INTO tracked_symbols (symbol, exchange) VALUES (?, ?)
         ON CONFLICT(symbol) DO NOTHING`,
		symbol, exchange,
	)
	return err
}

func (s *store) removeSymbol(symbol string) error {
	_, err := s.db.Exec(`DELETE FROM tracked_symbols WHERE symbol = ?`, symbol)
	return err
}

func (s *store) listSymbols() ([]TrackedSymbol, error) {
	rows, err := s.db.Query(
		`SELECT id, symbol, exchange, added_at FROM tracked_symbols ORDER BY added_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrackedSymbol
	for rows.Next() {
		var t TrackedSymbol
		if err := rows.Scan(&t.ID, &t.Symbol, &t.Exchange, &t.AddedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *store) symbolExists(symbol string) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(1) FROM tracked_symbols WHERE symbol = ?`, symbol,
	).Scan(&count)
	return count > 0, err
}

func (s *store) allTrackedSymbols() ([]string, error) {
	rows, err := s.db.Query(`SELECT symbol FROM tracked_symbols ORDER BY symbol`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var sym string
		if err := rows.Scan(&sym); err != nil {
			return nil, err
		}
		out = append(out, sym)
	}
	return out, rows.Err()
}

// --- daily_prices ---

// upsertPrice inserts or replaces one EOD price record.
func (s *store) upsertPrice(p DailyPrice) error {
	_, err := s.db.Exec(`
INSERT INTO daily_prices
    (symbol, date, open, high, low, close, prev_close, volume, market_cap, pe_ratio, pct_change)
VALUES (?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(symbol, date) DO UPDATE SET
    open=excluded.open, high=excluded.high, low=excluded.low,
    close=excluded.close, prev_close=excluded.prev_close,
    volume=excluded.volume, market_cap=excluded.market_cap,
    pe_ratio=excluded.pe_ratio, pct_change=excluded.pct_change,
    recorded_at=strftime('%Y-%m-%dT%H:%M:%SZ','now')`,
		p.Symbol, p.Date, p.Open, p.High, p.Low, p.Close, p.PrevClose,
		p.Volume, p.MarketCap, p.PERatio, p.PctChange,
	)
	return err
}

// upsertPriceBatch inserts a slice of records in a single transaction.
func (s *store) upsertPriceBatch(prices []DailyPrice) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`
INSERT INTO daily_prices
    (symbol, date, open, high, low, close, prev_close, volume, market_cap, pe_ratio, pct_change)
VALUES (?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(symbol, date) DO UPDATE SET
    open=excluded.open, high=excluded.high, low=excluded.low,
    close=excluded.close, prev_close=excluded.prev_close,
    volume=excluded.volume, market_cap=excluded.market_cap,
    pe_ratio=excluded.pe_ratio, pct_change=excluded.pct_change,
    recorded_at=strftime('%Y-%m-%dT%H:%M:%SZ','now')`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, p := range prices {
		if _, err := stmt.Exec(
			p.Symbol, p.Date, p.Open, p.High, p.Low, p.Close, p.PrevClose,
			p.Volume, p.MarketCap, p.PERatio, p.PctChange,
		); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// priceForDate returns the EOD record for a symbol on a given "YYYY-MM-DD" date.
func (s *store) priceForDate(symbol, date string) (*DailyPrice, error) {
	row := s.db.QueryRow(`
SELECT symbol, date, open, high, low, close, prev_close, volume, market_cap, pe_ratio, pct_change
FROM daily_prices WHERE symbol=? AND date=?`, symbol, date)
	p, err := scanPrice(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// pricesForRange returns EOD records for a symbol between from and to inclusive (YYYY-MM-DD).
func (s *store) pricesForRange(symbol, from, to string) ([]DailyPrice, error) {
	rows, err := s.db.Query(`
SELECT symbol, date, open, high, low, close, prev_close, volume, market_cap, pe_ratio, pct_change
FROM daily_prices WHERE symbol=? AND date>=? AND date<=?
ORDER BY date ASC`, symbol, from, to)
	if err != nil {
		return nil, err
	}
	return scanPrices(rows)
}

// latestPrices returns the most recent limit records for a symbol.
func (s *store) latestPrices(symbol string, limit int) ([]DailyPrice, error) {
	rows, err := s.db.Query(`
SELECT symbol, date, open, high, low, close, prev_close, volume, market_cap, pe_ratio, pct_change
FROM daily_prices WHERE symbol=?
ORDER BY date DESC LIMIT ?`, symbol, limit)
	if err != nil {
		return nil, err
	}
	prices, err := scanPrices(rows)
	if err != nil {
		return nil, err
	}
	// Reverse to return chronological order
	for i, j := 0, len(prices)-1; i < j; i, j = i+1, j-1 {
		prices[i], prices[j] = prices[j], prices[i]
	}
	return prices, nil
}

func scanPrice(row *sql.Row) (*DailyPrice, error) {
	var p DailyPrice
	err := row.Scan(
		&p.Symbol, &p.Date, &p.Open, &p.High, &p.Low, &p.Close,
		&p.PrevClose, &p.Volume, &p.MarketCap, &p.PERatio, &p.PctChange,
	)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func scanPrices(rows *sql.Rows) ([]DailyPrice, error) {
	defer rows.Close()
	var out []DailyPrice
	for rows.Next() {
		var p DailyPrice
		if err := rows.Scan(
			&p.Symbol, &p.Date, &p.Open, &p.High, &p.Low, &p.Close,
			&p.PrevClose, &p.Volume, &p.MarketCap, &p.PERatio, &p.PctChange,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// istDate returns today's date in IST as "YYYY-MM-DD".
func istDate() string {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	return time.Now().In(loc).Format("2006-01-02")
}

// formatErr wraps a store-level error with context.
func formatErr(op string, err error) error {
	return fmt.Errorf("store.%s: %w", op, err)
}
