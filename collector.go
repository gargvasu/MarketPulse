package main

import (
	"log"
	"time"
)

// collectHour / collectMinute define the IST wall-clock time at which EOD
// collection fires. NSE/BSE close at 15:30 IST; we wait 15 minutes for
// final prices to settle.
const (
	collectHour   = 15
	collectMinute = 45
)

// startCollector launches a background goroutine that fires once per trading
// day (Mon–Fri) at collectHour:collectMinute IST.
func startCollector(st *store) {
	go func() {
		for {
			next := nextCollectTime()
			log.Printf("[collector] next run scheduled at %s IST", next.Format("2006-01-02 15:04:05"))
			time.Sleep(time.Until(next))
			if err := collectAll(st); err != nil {
				log.Printf("[collector] ERROR: %v", err)
			}
		}
	}()
}

// nextCollectTime returns the next Mon–Fri occurrence of collectHour:collectMinute IST
// that is strictly in the future.
func nextCollectTime() time.Time {
	loc, _ := time.LoadLocation("Asia/Kolkata")
	now := time.Now().In(loc)

	candidate := time.Date(now.Year(), now.Month(), now.Day(),
		collectHour, collectMinute, 0, 0, loc)

	// Advance past weekends and past today's window if already missed.
	for {
		if candidate.After(now) && isWeekday(candidate) {
			return candidate
		}
		candidate = candidate.Add(24 * time.Hour)
	}
}

func isWeekday(t time.Time) bool {
	wd := t.Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

// collectAll fetches the current stock detail for every tracked symbol and
// upserts it as an EOD record for today's IST date.
func collectAll(st *store) error {
	symbols, err := st.allTrackedSymbols()
	if err != nil {
		return err
	}
	if len(symbols) == 0 {
		log.Println("[collector] no tracked symbols, skipping")
		return nil
	}

	date := istDate()
	log.Printf("[collector] collecting %d symbols for %s", len(symbols), date)

	var prices []DailyPrice
	for _, sym := range symbols {
		detail, err := getStockDetail(sym)
		if err != nil || detail == nil {
			log.Printf("[collector] WARN: no data for %s: %v", sym, err)
			continue
		}
		p := DailyPrice{
			Symbol:    sym,
			Date:      date,
			Open:      detail.Open,
			High:      detail.DayHigh,
			Low:       detail.DayLow,
			Close:     detail.LastPrice,
			PrevClose: detail.PreviousClose,
			MarketCap: detail.MarketCap,
			PERatio:   detail.PERatio,
			PctChange: detail.PercentChange,
		}
		if detail.Volume != nil {
			v := int64(*detail.Volume)
			p.Volume = &v
		}
		prices = append(prices, p)
	}

	if len(prices) == 0 {
		log.Println("[collector] no price data fetched")
		return nil
	}

	if err := st.upsertPriceBatch(prices); err != nil {
		return err
	}
	log.Printf("[collector] stored %d EOD records for %s", len(prices), date)
	return nil
}

// backfillSymbol fetches up to 365 days of OHLC history for symbol and bulk-inserts
// into daily_prices. Called when a symbol is first added to the watchlist.
func backfillSymbol(st *store, symbol string) {
	go func() {
		log.Printf("[backfill] starting for %s", symbol)
		records, err := fetchDailyOHLC(symbol, 365)
		if err != nil || len(records) == 0 {
			log.Printf("[backfill] no history for %s: %v", symbol, err)
			return
		}
		prices := make([]DailyPrice, 0, len(records))
		for _, r := range records {
			open, high, low, close_ := r.Open, r.High, r.Low, r.Close
			vol := r.Volume
			prices = append(prices, DailyPrice{
				Symbol: symbol,
				Date:   r.Date,
				Open:   &open,
				High:   &high,
				Low:    &low,
				Close:  &close_,
				Volume: &vol,
			})
		}
		if err := st.upsertPriceBatch(prices); err != nil {
			log.Printf("[backfill] upsert error for %s: %v", symbol, err)
			return
		}
		log.Printf("[backfill] inserted %d days of history for %s", len(prices), symbol)
	}()
}
