# MarketPulse — Indian Stock Market API

Free, no-auth REST API for real-time NSE and BSE stock data, powered by Yahoo Finance. Built with Go. Drop it into n8n, Zapier, Make, Node-RED, trading bots, portfolio trackers, or any HTTP client and get live Nifty 50 / Sensex data as clean JSON.

**Version:** 3.0 · **License:** MIT · **Port:** 8787

---

## Features

- **Dual-exchange** — NSE (`.NS`) and BSE (`.BO`); auto-detected from symbol suffix, default NSE
- **Multi-source search** — local cache + NSE autocomplete + Yahoo Finance, results merged and deduplicated
- **Rich single-stock detail** — 20+ fields: price, change %, OHLC, 52-week range, volume, market cap, P/E, dividend yield, EPS, book value, sector, industry
- **Batch quotes** — fetch multiple symbols in one call, mix NSE and BSE freely
- **Two response formats** — plain numbers (`res=num`) or values-with-units objects (`res=val`)
- **30+ pre-cached symbols** — instant lookup for popular Nifty 50 names without a network round-trip
- **Timeseries storage** — SQLite-backed EOD price history; add symbols to a global watchlist, history is collected automatically every trading day at 15:45 IST and backfilled for the past year on first add
- **Interactive docs** — Swagger UI at `/docs`, OpenAPI 3.0 spec at `/openapi.json`
- **Docker-ready** — multi-stage build, Docker Compose with persistent volume for the database

---

## Quick Start

**Run locally**
```bash
go run .
# Listening on http://0.0.0.0:8787
# SQLite DB created at ./marketpulse.db (override with DB_PATH env var)
```

**Docker Compose** (recommended — DB file survives restarts)
```bash
docker compose up --build
# API on http://localhost:8787
# SQLite at named volume db_data:/data/marketpulse.db
```

**Docker (standalone)**
```bash
docker build -t marketpulse .
docker run -p 8787:8787 -v marketpulse_data:/data marketpulse
```

---

## API Reference

### `GET /`
Returns API metadata: version, status, feature list, exchange details, and all endpoint descriptions.

---

### `GET /search?q={query}`
Search for stocks by company name or symbol. Queries the local symbol cache, NSE autocomplete, and Yahoo Finance in parallel.

| Parameter | Required | Description |
|---|---|---|
| `q` | yes | Company name or ticker, e.g. `reliance`, `TCS`, `indian oil` |

**Example**
```
GET /search?q=infosys
```

```json
{
  "status": "success",
  "query": "infosys",
  "total_results": 3,
  "results": [
    {
      "symbol": "INFY",
      "company_name": "Infosys Limited",
      "sector": "Technology",
      "industry": "Information Technology Services",
      "api_url": "/stock?symbol=INFY",
      "nse_url": "/stock?symbol=INFY.NS",
      "bse_url": "/stock?symbol=INFY.BO"
    }
  ],
  "note": "Add .NS for NSE or .BO for BSE to the symbol. Default is NSE.",
  "timestamp": "2025-01-01 12:00:00"
}
```

---

### `GET /stock?symbol={SYMBOL}&res={num|val}`
Live price and full details for a single stock.

| Parameter | Required | Default | Description |
|---|---|---|---|
| `symbol` | yes | — | Stock symbol, e.g. `ITC`, `ITC.NS`, `ITC.BO` |
| `res` | no | `val` | Response format: `num` for plain numbers, `val` for values with units |

**Exchange selection via suffix**

| Suffix | Exchange |
|---|---|
| `.NS` | NSE (default when no suffix) |
| `.BO` | BSE |

**Example**
```
GET /stock?symbol=RELIANCE&res=num
```

```json
{
  "status": "success",
  "symbol": "RELIANCE",
  "exchange": "NSE",
  "ticker": "RELIANCE.NS",
  "response_format": "numeric_only",
  "data": {
    "company_name": "Reliance Industries Limited",
    "last_price": 2854.50,
    "change": 23.10,
    "percent_change": 0.82,
    "previous_close": 2831.40,
    "open": 2840.00,
    "day_high": 2870.00,
    "day_low": 2830.50,
    "year_high": 3024.90,
    "year_low": 2220.30,
    "volume": 4823100,
    "market_cap": 19325000000000,
    "pe_ratio": 28.45,
    "dividend_yield": 0.35,
    "book_value": 1102.60,
    "earnings_per_share": 100.42,
    "sector": "Energy",
    "industry": "Oil & Gas Integrated",
    "currency": "INR",
    "last_update": "2025-01-01",
    "timestamp": "2025-01-01 12:00:00"
  },
  "alternate_exchange": {
    "exchange": "BSE",
    "ticker": "RELIANCE.BO",
    "api_url": "/stock?symbol=RELIANCE.BO"
  }
}
```

With `res=val`, numeric fields become `{"value": 2854.50, "unit": "INR"}` and market cap is auto-scaled to Crores or Lakhs.

---

### `GET /stock/list?symbols={SYM1,SYM2,...}&res={num|val}`
Batch quotes for multiple symbols in a single call. Returns a lighter field set (no sector, industry, OHLC, or 52-week range).

| Parameter | Required | Default | Description |
|---|---|---|---|
| `symbols` | yes | — | Comma-separated symbols, e.g. `ITC,TCS.NS,INFY.BO` |
| `res` | no | `val` | Response format: `num` or `val` |

**Example**
```
GET /stock/list?symbols=ITC,TCS,HDFCBANK&res=num
```

```json
{
  "status": "success",
  "response_format": "numeric_only",
  "count": 3,
  "stocks": [
    {
      "symbol": "ITC",
      "exchange": "NSE",
      "ticker": "ITC.NS",
      "company_name": "ITC Limited",
      "last_price": 428.75,
      "change": -1.25,
      "percent_change": -0.29,
      "volume": 9820000,
      "market_cap": 5345000000000,
      "pe_ratio": 27.1
    }
  ],
  "timestamp": "2025-01-01 12:00:00"
}
```

---

### `GET /symbols`
Lists all pre-cached company-name → symbol mappings (30+ entries). Each entry includes NSE and BSE ticker variants and direct API URLs.

---

### `GET /docs`
Interactive Swagger UI for exploring and testing all endpoints in the browser.

### `GET /openapi.json`
OpenAPI 3.0 specification in JSON format.

---

## Response Formats

| `res=` | Numeric fields | Best for |
|---|---|---|
| `val` (default) | `{"value": 28.45, "unit": "x"}` — market cap auto-scaled to Crores/Lakhs | Display, dashboards |
| `num` | Plain number, e.g. `28.45` | Automation, calculations, sorting |

---

## Pre-Cached Symbols

The local cache provides instant, zero-latency lookups for 30+ popular stocks including RELIANCE, TCS, INFY, HDFCBANK, ICICIBANK, ITC, BHARTIARTL, SBIN, WIPRO, HINDUNILVR, MARUTI, ASIANPAINT, BAJFINANCE, TITAN, LT, ONGC, NTPC, POWERGRID, COALINDIA, ADANIENT, SUNPHARMA, DRREDDY, CIPLA, M&M, and more.

Use `GET /symbols` to see the full list.

---

## Symbol Tracking & Timeseries History

MarketPulse maintains a **global watchlist** of symbols to track. Every weekday at **15:45 IST** (after NSE/BSE close) the collector fetches the final OHLC price for every tracked symbol and stores it. When a symbol is first added, the past **365 days** of OHLC history are backfilled from Yahoo Finance in the background.

Data is stored in a SQLite database (file path set via `DB_PATH` env var, default `./marketpulse.db`).

### `GET /track`
List all currently tracked symbols.

```json
{
  "status": "success",
  "count": 2,
  "symbols": [
    {"id": 1, "symbol": "RELIANCE.NS", "exchange": "NSE", "added_at": "2025-01-01T10:00:00Z"},
    {"id": 2, "symbol": "TCS.NS",      "exchange": "NSE", "added_at": "2025-01-01T10:01:00Z"}
  ]
}
```

### `POST /track`
Add a symbol to the watchlist. Triggers a background 1-year backfill.

```bash
curl -X POST http://localhost:8787/track \
  -H "Content-Type: application/json" \
  -d '{"symbol": "INFY.NS"}'
```

```json
{
  "status": "success",
  "symbol": "INFY.NS",
  "exchange": "NSE",
  "message": "symbol added; backfilling 1 year of history in background"
}
```

Symbols without a suffix default to NSE (e.g. `{"symbol": "INFY"}` → `INFY.NS`). Use `.BO` suffix for BSE.

### `DELETE /track/{symbol}`
Remove a symbol from the watchlist. Stored historical data is **preserved**.

```bash
curl -X DELETE http://localhost:8787/track/INFY.NS
```

### `POST /collect`
Manually trigger an immediate EOD collection for all tracked symbols. Useful for catch-up after a missed scheduled run or for testing.

```bash
curl -X POST http://localhost:8787/collect
```

---

### `GET /history`
Query stored EOD price records. Three query modes, all require `?symbol=`:

| Mode | Parameters | Description |
|---|---|---|
| Single day | `?symbol=X&date=YYYY-MM-DD` | One EOD record |
| Date range | `?symbol=X&from=YYYY-MM-DD&to=YYYY-MM-DD` | All records in range (inclusive) |
| Latest N | `?symbol=X&limit=N` | Most recent N days (default 30, max 365) |

**Single day example**
```
GET /history?symbol=RELIANCE.NS&date=2025-01-15
```
```json
{
  "status": "success",
  "symbol": "RELIANCE.NS",
  "date": "2025-01-15",
  "data": {
    "symbol": "RELIANCE.NS",
    "date": "2025-01-15",
    "open": 2820.0,
    "high": 2875.5,
    "low": 2815.0,
    "close": 2854.5,
    "prev_close": 2831.4,
    "volume": 4823100,
    "market_cap": 19325000000000,
    "pe_ratio": 28.45,
    "pct_change": 0.82
  }
}
```

**Date range example**
```
GET /history?symbol=TCS.NS&from=2025-01-01&to=2025-01-31
```
```json
{
  "status": "success",
  "symbol": "TCS.NS",
  "from": "2025-01-01",
  "to": "2025-01-31",
  "count": 21,
  "data": [ ... ]
}
```

**Latest 7 days**
```
GET /history?symbol=INFY.NS&limit=7
```

---

Data is sourced from Yahoo Finance and is provided for **educational and informational purposes only**. It may be delayed or inaccurate. Do not use it as the sole basis for financial decisions. Always verify data from official exchange sources before trading.
