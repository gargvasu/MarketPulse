package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

func jsonResponse(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func timestamp() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}

// parseResFormat validates the ?res= parameter and returns (withUnits, ok).
func parseResFormat(r *http.Request) (bool, bool) {
	res := strings.ToLower(r.URL.Query().Get("res"))
	if res == "" {
		res = "val"
	}
	if res != "num" && res != "val" {
		return false, false
	}
	return res == "val", true
}

func handleHome(w http.ResponseWriter, _ *http.Request) {
	jsonResponse(w, 200, map[string]any{
		"message": "NSE/BSE Stock Price API with Smart Search & Flexible Output",
		"version": "3.0",
		"status":  "operational",
		"features": []string{
			"Support for both NSE and BSE exchanges",
			"Automatic exchange detection from symbol suffix",
			"Multi-source search (Local Cache + Yahoo Finance)",
			"Real-time stock prices via Yahoo Finance",
			"30+ pre-cached popular stock symbols",
			"Flexible output: Simple numbers OR Values with units",
			"Smart number formatting for readability",
		},
		"exchanges": map[string]any{
			"NSE": map[string]any{"description": "National Stock Exchange", "suffix": ".NS", "example": "ITC.NS, RELIANCE.NS", "default": true},
			"BSE": map[string]any{"description": "Bombay Stock Exchange", "suffix": ".BO", "example": "ITC.BO, RELIANCE.BO", "default": false},
		},
		"endpoints": map[string]any{
			"/search":     map[string]string{"description": "Search for stocks by company name", "method": "GET", "parameters": "q=SEARCH_TERM"},
			"/stock":      map[string]string{"description": "Get single stock details", "method": "GET", "parameters": "symbol=STOCK_SYMBOL, res=num|val (optional)"},
			"/stock/list": map[string]string{"description": "Get multiple stock details (batched, no sector field)", "method": "GET", "parameters": "symbols=STOCK1,STOCK2, res=num|val (optional)"},
			"/symbols":    map[string]string{"description": "List all available cached symbols", "method": "GET"},
			"/docs":       map[string]string{"description": "Interactive Swagger UI", "method": "GET"},
			"/openapi.json": map[string]string{"description": "OpenAPI 3.0 specification", "method": "GET"},
		},
		"response_formats": map[string]string{
			"res=num": "Simple numeric values",
			"res=val": "Values with units",
		},
	})
}

func handleSearch(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		jsonResponse(w, 400, map[string]any{
			"status":  "error",
			"message": "Please provide a search query using ?q=SEARCH_TERM",
			"example": "/search?q=indian oil",
		})
		return
	}

	cacheRes := searchInCache(query)

	// Run the three network sources concurrently, same as Promise.all in the original.
	type chanResult struct{ results []searchResult }
	nseCh := make(chan chanResult, 1)
	yahooCh := make(chan chanResult, 1)
	directCh := make(chan chanResult, 1)

	go func() { nseCh <- chanResult{tryNseAutocomplete(query)} }()
	go func() { yahooCh <- chanResult{searchYahoo(query)} }()
	go func() { directCh <- chanResult{searchYahooDirect(query)} }()

	nseRes := (<-nseCh).results
	yahooRes := (<-yahooCh).results
	directRes := (<-directCh).results

	seen := make(map[string]bool)
	var results []searchResult
	for _, item := range append(append(append(nseRes, toSearchResults(cacheRes)...), yahooRes...), directRes...) {
		if item.Symbol != "" && !seen[item.Symbol] {
			seen[item.Symbol] = true
			results = append(results, item)
		}
	}

	if len(results) == 0 {
		jsonResponse(w, 404, map[string]any{
			"status":  "error",
			"message": fmt.Sprintf("No results found for: %s", query),
			"hint":    "Try searching with stock symbol (e.g., TCS, INFY, RELIANCE) or common company names",
			"suggestions": []string{
				"For Indian Oil, try: IOC",
				"For Reliance, try: RELIANCE",
				"For TCS, try: TCS",
				"For Infosys, try: INFY",
			},
		})
		return
	}

	for i := range results {
		results[i].APIURL = "/stock?symbol=" + results[i].Symbol
		results[i].NSEURL = "/stock?symbol=" + results[i].Symbol + ".NS"
		results[i].BSEURL = "/stock?symbol=" + results[i].Symbol + ".BO"
	}

	jsonResponse(w, 200, map[string]any{
		"status":        "success",
		"query":         query,
		"total_results": len(results),
		"results":       results,
		"note":          "Add .NS for NSE or .BO for BSE to the symbol. Default is NSE.",
		"timestamp":     timestamp(),
	})
}

// toSearchResults converts a []searchResult slice (already the right type) — exists
// to satisfy the generic append in handleSearch without a type assertion loop.
func toSearchResults(in []searchResult) []searchResult { return in }

func handleStock(w http.ResponseWriter, r *http.Request) {
	symbolInput := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("symbol")))
	if symbolInput == "" {
		jsonResponse(w, 400, map[string]any{
			"status":  "error",
			"message": "Please provide a stock symbol using ?symbol=STOCKNAME",
			"hint":    "Use /search?q=company_name to find the correct symbol",
			"examples": []string{
				"/stock?symbol=ITC (NSE - default)",
				"/stock?symbol=ITC.NS (NSE - explicit)",
				"/stock?symbol=ITC.BO (BSE)",
			},
		})
		return
	}

	withUnits, ok := parseResFormat(r)
	if !ok {
		jsonResponse(w, 400, map[string]any{
			"status":   "error",
			"message":  "Invalid response type. Use res=num for numbers only or res=val for values with units",
			"examples": []string{"/stock?symbol=ITC&res=num", "/stock?symbol=ITC&res=val"},
		})
		return
	}

	cleanSymbol, suffix := determineExchange(symbolInput)
	ticker := cleanSymbol + suffix
	exchangeName := "NSE"
	if suffix == ".BO" {
		exchangeName = "BSE"
	}

	detail, err := getStockDetail(ticker)
	if err != nil || detail == nil {
		altSuffix := ".BO"
		if exchangeName == "BSE" {
			altSuffix = ".NS"
		}
		jsonResponse(w, 404, map[string]any{
			"status":  "error",
			"message": fmt.Sprintf("No data found for symbol: %s on %s. Stock may not exist or market is closed.", cleanSymbol, exchangeName),
			"hint":    fmt.Sprintf("Try the other exchange: %s%s", cleanSymbol, altSuffix),
			"note":    "Markets are closed on weekends and holidays",
		})
		return
	}

	resFormat := "numeric_only"
	if withUnits {
		resFormat = "values_with_units"
	}

	lastUpdate := "N/A"
	if detail.LastUpdateEpoch != nil {
		lastUpdate = time.Unix(int64(*detail.LastUpdateEpoch), 0).UTC().Format("2006-01-02")
	}

	altExchange, altTicker, altURL := "BSE", cleanSymbol+".BO", "/stock?symbol="+cleanSymbol+".BO"
	if exchangeName == "BSE" {
		altExchange, altTicker, altURL = "NSE", cleanSymbol+".NS", "/stock?symbol="+cleanSymbol+".NS"
	}

	currency := detail.Currency
	if currency == "" {
		currency = "INR"
	}

	jsonResponse(w, 200, map[string]any{
		"status":          "success",
		"symbol":          cleanSymbol,
		"exchange":        exchangeName,
		"ticker":          ticker,
		"response_format": resFormat,
		"data": map[string]any{
			"company_name":       detail.CompanyName,
			"last_price":         formatCurrency(detail.LastPrice, withUnits),
			"change":             formatCurrency(detail.Change, withUnits),
			"percent_change":     formatPercentage(detail.PercentChange, withUnits),
			"previous_close":     formatCurrency(detail.PreviousClose, withUnits),
			"open":               formatCurrency(detail.Open, withUnits),
			"day_high":           formatCurrency(detail.DayHigh, withUnits),
			"day_low":            formatCurrency(detail.DayLow, withUnits),
			"year_high":          formatCurrency(detail.YearHigh, withUnits),
			"year_low":           formatCurrency(detail.YearLow, withUnits),
			"volume":             formatVolume(detail.Volume, withUnits),
			"market_cap":         formatMarketCap(detail.MarketCap, withUnits),
			"pe_ratio":           formatRatio(detail.PERatio, withUnits),
			"dividend_yield":     formatPercentage(detail.DividendYield, withUnits),
			"book_value":         formatCurrency(detail.BookValue, withUnits),
			"earnings_per_share": formatCurrency(detail.EPS, withUnits),
			"sector":             detail.Sector,
			"industry":           detail.Industry,
			"currency":           currency,
			"last_update":        lastUpdate,
			"timestamp":          timestamp(),
		},
		"alternate_exchange": map[string]string{
			"exchange": altExchange,
			"ticker":   altTicker,
			"api_url":  altURL,
		},
	})
}

func handleStockList(w http.ResponseWriter, r *http.Request) {
	symbolsParam := r.URL.Query().Get("symbols")
	if symbolsParam == "" {
		jsonResponse(w, 400, map[string]any{
			"status":  "error",
			"message": "Please provide stock symbols using ?symbols=STOCK1,STOCK2",
			"examples": []string{
				"/stock/list?symbols=ITC,TCS,INFY (default NSE)",
				"/stock/list?symbols=ITC.NS,TCS.BO,INFY (mixed exchanges)",
			},
		})
		return
	}

	withUnits, ok := parseResFormat(r)
	if !ok {
		jsonResponse(w, 400, map[string]any{
			"status":  "error",
			"message": "Invalid response type. Use res=num for numbers only or res=val for values with units",
		})
		return
	}

	type parsed struct {
		clean, exchange, ticker string
	}
	var items []parsed
	for _, s := range strings.Split(symbolsParam, ",") {
		clean, suffix := determineExchange(strings.TrimSpace(s))
		exName := "NSE"
		if suffix == ".BO" {
			exName = "BSE"
		}
		items = append(items, parsed{clean, exName, clean + suffix})
	}

	tickers := make([]string, len(items))
	for i, p := range items {
		tickers[i] = p.ticker
	}
	quotes, err := getQuoteBatch(tickers)
	if err != nil {
		quotes = map[string]*QuoteSummary{}
	}

	resFormat := "numeric_only"
	if withUnits {
		resFormat = "values_with_units"
	}

	stocks := make([]map[string]any, 0, len(items))
	for _, p := range items {
		q := quotes[p.ticker]
		if q == nil {
			stocks = append(stocks, map[string]any{
				"symbol": p.clean, "exchange": p.exchange, "ticker": p.ticker,
				"error": "No data available",
			})
			continue
		}
		stocks = append(stocks, map[string]any{
			"symbol":         p.clean,
			"exchange":       p.exchange,
			"ticker":         p.ticker,
			"company_name":   q.CompanyName,
			"last_price":     formatCurrency(q.LastPrice, withUnits),
			"change":         formatCurrency(q.Change, withUnits),
			"percent_change": formatPercentage(q.PercentChange, withUnits),
			"volume":         formatVolume(q.Volume, withUnits),
			"market_cap":     formatMarketCap(q.MarketCap, withUnits),
			"pe_ratio":       formatRatio(q.PERatio, withUnits),
		})
	}

	jsonResponse(w, 200, map[string]any{
		"status":          "success",
		"response_format": resFormat,
		"count":           len(stocks),
		"stocks":          stocks,
		"timestamp":       timestamp(),
	})
}

func handleSymbols(w http.ResponseWriter, _ *http.Request) {
	symbols := make([]map[string]string, 0, len(nseSymbols))
	for term, sym := range nseSymbols {
		symbols = append(symbols, map[string]string{
			"search_term": term,
			"symbol":      sym,
			"nse_ticker":  sym + ".NS",
			"bse_ticker":  sym + ".BO",
			"api_url_nse": "/stock?symbol=" + sym + ".NS",
			"api_url_bse": "/stock?symbol=" + sym + ".BO",
		})
	}
	jsonResponse(w, 200, map[string]any{
		"status":        "success",
		"total_symbols": len(symbols),
		"symbols":       symbols,
		"note":          "Most stocks are available on both NSE (.NS) and BSE (.BO). Default is NSE.",
	})
}

func main() {
	db, err := openDB(dbPath())
	if err != nil {
		log.Fatalf("database init: %v", err)
	}
	defer db.Close()

	st := newStore(db)
	startCollector(st)

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			jsonResponse(w, 404, map[string]string{"status": "error", "message": "Not found"})
			return
		}
		handleHome(w, r)
	})
	mux.HandleFunc("/search", handleSearch)
	mux.HandleFunc("/stock/list", handleStockList) // must be registered before /stock
	mux.HandleFunc("/stock", handleStock)
	mux.HandleFunc("/symbols", handleSymbols)
	mux.HandleFunc("/docs", handleDocs)
	mux.HandleFunc("/openapi.json", handleOpenAPISpec)

	// Tracking & history endpoints
	mux.HandleFunc("/track", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			handleListTrack(st)(w, r)
		case http.MethodPost:
			handleAddTrack(st)(w, r)
		default:
			jsonResponse(w, 405, map[string]string{"status": "error", "message": "method not allowed"})
		}
	})
	mux.HandleFunc("/track/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			jsonResponse(w, 405, map[string]string{"status": "error", "message": "method not allowed"})
			return
		}
		handleRemoveTrack(st)(w, r)
	})
	mux.HandleFunc("/collect", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			handleCollect(st)(w, r)
		case http.MethodGet:
			handleCollectStatus(w, r)
		default:
			jsonResponse(w, 405, map[string]string{"status": "error", "message": "method not allowed"})
		}
	})
	mux.HandleFunc("/history", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			jsonResponse(w, 405, map[string]string{"status": "error", "message": "method not allowed"})
			return
		}
		handleHistory(st)(w, r)
	})

	addr := ":8787"
	fmt.Printf("Ready on http://0.0.0.0%s\n", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
