package main

import (
	"net/http"
	"strconv"
	"strings"
)

// handleHistory handles GET /history
//
// Query modes (all require ?symbol=):
//
//	?symbol=X&date=YYYY-MM-DD         → single day
//	?symbol=X&from=YYYY-MM-DD&to=...  → date range (inclusive)
//	?symbol=X&limit=N                 → latest N days (default 30)
func handleHistory(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		rawSym := strings.TrimSpace(q.Get("symbol"))
		if rawSym == "" {
			jsonResponse(w, 400, map[string]any{
				"status":  "error",
				"message": "symbol parameter required",
				"examples": []string{
					"/history?symbol=RELIANCE.NS&date=2025-01-15",
					"/history?symbol=TCS.NS&from=2025-01-01&to=2025-01-31",
					"/history?symbol=INFY.NS&limit=30",
				},
			})
			return
		}

		clean, suffix := determineExchange(rawSym)
		symbol := clean + suffix

		// --- single day ---
		if date := q.Get("date"); date != "" {
			if !validDate(date) {
				jsonResponse(w, 400, map[string]any{"status": "error", "message": "date must be YYYY-MM-DD"})
				return
			}
			p, err := st.priceForDate(symbol, date)
			if err != nil {
				jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
				return
			}
			if p == nil {
				jsonResponse(w, 404, map[string]any{
					"status":  "error",
					"message": "no data for " + symbol + " on " + date,
					"hint":    "ensure the symbol is tracked and collection has run for that date",
				})
				return
			}
			jsonResponse(w, 200, map[string]any{
				"status": "success",
				"symbol": symbol,
				"date":   date,
				"data":   p,
			})
			return
		}

		// --- date range ---
		from, to := q.Get("from"), q.Get("to")
		if from != "" || to != "" {
			if !validDate(from) || !validDate(to) {
				jsonResponse(w, 400, map[string]any{"status": "error", "message": "from and to must be YYYY-MM-DD"})
				return
			}
			if from > to {
				jsonResponse(w, 400, map[string]any{"status": "error", "message": "from must be <= to"})
				return
			}
			prices, err := st.pricesForRange(symbol, from, to)
			if err != nil {
				jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
				return
			}
			if prices == nil {
				prices = []DailyPrice{}
			}
			jsonResponse(w, 200, map[string]any{
				"status": "success",
				"symbol": symbol,
				"from":   from,
				"to":     to,
				"count":  len(prices),
				"data":   prices,
			})
			return
		}

		// --- latest N days (default) ---
		limit := 30
		if lStr := q.Get("limit"); lStr != "" {
			if n, err := strconv.Atoi(lStr); err == nil && n > 0 {
				if n > 365 {
					n = 365
				}
				limit = n
			} else {
				jsonResponse(w, 400, map[string]any{"status": "error", "message": "limit must be a positive integer (max 365)"})
				return
			}
		}
		prices, err := st.latestPrices(symbol, limit)
		if err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}
		if prices == nil {
			prices = []DailyPrice{}
		}
		jsonResponse(w, 200, map[string]any{
			"status": "success",
			"symbol": symbol,
			"limit":  limit,
			"count":  len(prices),
			"data":   prices,
		})
	}
}

// validDate checks that s matches YYYY-MM-DD loosely (length + separator positions).
func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	return s[4] == '-' && s[7] == '-'
}
