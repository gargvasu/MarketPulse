package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// handleListTrack handles GET /track — list all tracked symbols.
func handleListTrack(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		syms, err := st.listSymbols()
		if err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}
		if syms == nil {
			syms = []TrackedSymbol{}
		}
		jsonResponse(w, 200, map[string]any{
			"status":  "success",
			"count":   len(syms),
			"symbols": syms,
		})
	}
}

// handleAddTrack handles POST /track — add a symbol to the watchlist.
//
//	Body: {"symbol": "RELIANCE.NS"}
//
// If the symbol is new, a 1-year backfill is kicked off in the background.
func handleAddTrack(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Symbol string `json:"symbol"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Symbol) == "" {
			jsonResponse(w, 400, map[string]any{
				"status":  "error",
				"message": `request body must be JSON with a non-empty "symbol" field`,
				"example": `{"symbol": "RELIANCE.NS"}`,
			})
			return
		}

		clean, suffix := determineExchange(body.Symbol)
		sym := clean + suffix
		exchange := "NSE"
		if suffix == ".BO" {
			exchange = "BSE"
		}

		exists, err := st.symbolExists(sym)
		if err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}

		if err := st.addSymbol(sym, exchange); err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}

		message := "symbol is already tracked"
		if !exists {
			message = "symbol added; backfilling 1 year of history in background"
			backfillSymbol(st, sym)
		}

		jsonResponse(w, 200, map[string]any{
			"status":   "success",
			"symbol":   sym,
			"exchange": exchange,
			"message":  message,
		})
	}
}

// handleRemoveTrack handles DELETE /track/{symbol} — remove a symbol.
// Historical price data is preserved.
func handleRemoveTrack(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Path: /track/{symbol}
		sym := strings.TrimPrefix(r.URL.Path, "/track/")
		sym = strings.TrimSpace(strings.ToUpper(sym))
		if sym == "" {
			jsonResponse(w, 400, map[string]any{
				"status":  "error",
				"message": "symbol required in path: DELETE /track/{symbol}",
			})
			return
		}

		// Normalize exchange suffix
		clean, suffix := determineExchange(sym)
		sym = clean + suffix

		exists, err := st.symbolExists(sym)
		if err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}
		if !exists {
			jsonResponse(w, 404, map[string]any{
				"status":  "error",
				"message": sym + " is not in the tracked list",
			})
			return
		}

		if err := st.removeSymbol(sym); err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}

		jsonResponse(w, 200, map[string]any{
			"status":  "success",
			"symbol":  sym,
			"message": "symbol removed from tracking; historical data preserved",
		})
	}
}

// handleCollect handles POST /collect — manually triggers an immediate EOD
// collection for all tracked symbols. Useful for catch-up after a missed run
// or for testing.
func handleCollect(st *store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := collectAll(st); err != nil {
			jsonResponse(w, 500, map[string]any{"status": "error", "message": err.Error()})
			return
		}
		jsonResponse(w, 200, map[string]any{
			"status":  "success",
			"message": "EOD collection completed",
			"date":    istDate(),
		})
	}
}
