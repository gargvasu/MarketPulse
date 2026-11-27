# MarketPulse — Indian Stock Market API

Free, no-auth REST API for real-time NSE and BSE stock data, powered by Yahoo Finance. Built with Go and zero external dependencies. Drop it into n8n, Zapier, Make, Node-RED, trading bots, portfolio trackers, or any HTTP client and get live Nifty 50 / Sensex data as clean JSON.

**Version:** 3.0 · **License:** MIT · **Port:** 8787

---

## Features

- **Dual-exchange** — NSE (`.NS`) and BSE (`.BO`); auto-detected from symbol suffix, default NSE
- **Multi-source search** — local cache + NSE autocomplete + Yahoo Finance, results merged and deduplicated
- **Rich single-stock detail** — 20+ fields: price, change %, OHLC, 52-week range, volume, market cap, P/E, dividend yield, EPS, book value, sector, industry
- **Batch quotes** — fetch up to N symbols in one call, mix NSE and BSE freely
- **Two response formats** — plain numbers (`res=num`) or values-with-units objects (`res=val`)
- **30+ pre-cached symbols** — instant lookup for popular Nifty 50 names without a network round-trip
- **Interactive docs** — Swagger UI at `/docs`, OpenAPI 3.0 spec at `/openapi.json`
- **Docker-ready** — multi-stage build, final image ~10 MB

---

## Quick Start

**Run locally**
```bash
go run .
# Listening on http://0.0.0.0:8787
```

**Docker**
```bash
docker build -t marketpulse .
docker run -p 8787:8787 marketpulse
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

## Disclaimer

Data is sourced from Yahoo Finance and is provided for **educational and informational purposes only**. It may be delayed or inaccurate. Do not use it as the sole basis for financial decisions. Always verify data from official exchange sources before trading.
