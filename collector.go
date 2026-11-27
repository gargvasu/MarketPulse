package main

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// collectHour / collectMinute define the IST wall-clock time at which EOD
// collection fires. NSE/BSE close at 15:30 IST; we wait 15 minutes for
// final prices to settle.
const (
	collectHour   = 15
	collectMinute = 45
)

// fetchSem is a counting semaphore that caps concurrent Yahoo Finance requests
// across both the daily collector and backfill goroutines.
// Size is read from FETCH_WORKERS env var (default 5).
var fetchSem chan struct{}

func init() {
	workers := 5
	if v := os.Getenv("FETCH_WORKERS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			workers = n
		}
	}
	fetchSem = make(chan struct{}, workers)
}

// jobState tracks the state of the most recent (or running) collection.
type jobState struct {
	mu        sync.Mutex
	running   bool
	lastStart time.Time
	lastEnd   time.Time
	succeeded int
	failed    []string
}

// collectorJob is the package-level job state, accessed by handlers and the scheduler.
var collectorJob jobState

// JobSnapshot is a lock-free copy of jobState for JSON serialisation.
type JobSnapshot struct {
	Running   bool     `json:"running"`
	LastStart string   `json:"last_start,omitempty"`
	LastEnd   string   `json:"last_end,omitempty"`
	Succeeded int      `json:"succeeded"`
	Failed    []string `json:"failed"`
}

func (j *jobState) snapshot() JobSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := JobSnapshot{
		Running:   j.running,
		Succeeded: j.succeeded,
		Failed:    j.failed,
	}
	if !j.lastStart.IsZero() {
		s.LastStart = j.lastStart.UTC().Format(time.RFC3339)
	}
	if !j.lastEnd.IsZero() {
		s.LastEnd = j.lastEnd.UTC().Format(time.RFC3339)
	}
	return s
}

// claimRun atomically marks a collection as running.
// Returns false if one is already in progress.
func claimRun() bool {
	collectorJob.mu.Lock()
	defer collectorJob.mu.Unlock()
	if collectorJob.running {
		return false
	}
	collectorJob.running = true
	collectorJob.lastStart = time.Now().UTC()
	collectorJob.succeeded = 0
	collectorJob.failed = nil
	return true
}

func finishRun() {
	collectorJob.mu.Lock()
	collectorJob.running = false
	collectorJob.lastEnd = time.Now().UTC()
	collectorJob.mu.Unlock()
}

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

// collectAll is the public entry point for a collection run.
// It claims the running slot, delegates to doCollect, then releases the slot.
// Returns an error if a run is already in progress.
func collectAll(st *store) error {
	if !claimRun() {
		return fmt.Errorf("collection already in progress")
	}
	defer finishRun()
	return doCollect(st)
}

// doCollect fetches all tracked symbols concurrently (bounded by fetchSem)
// and upserts the results as EOD price records.
func doCollect(st *store) error {
	symbols, err := st.allTrackedSymbols()
	if err != nil {
		return err
	}
	if len(symbols) == 0 {
		log.Println("[collector] no tracked symbols, skipping")
		return nil
	}

	date := istDate()
	log.Printf("[collector] collecting %d symbols for %s (workers=%d)", len(symbols), date, cap(fetchSem))

	var (
		mu     sync.Mutex
		prices []DailyPrice
		failed []string
	)

	var wg sync.WaitGroup
	for _, sym := range symbols {
		sym := sym
		wg.Add(1)
		go func() {
			defer wg.Done()
			fetchSem <- struct{}{}        // acquire
			defer func() { <-fetchSem }() // release

			detail := fetchWithRetry(sym, 3)
			if detail == nil {
				log.Printf("[collector] WARN: all retries exhausted for %s", sym)
				mu.Lock()
				failed = append(failed, sym)
				mu.Unlock()
				return
			}

			p := priceFromDetail(sym, date, detail)
			mu.Lock()
			prices = append(prices, p)
			mu.Unlock()
		}()
	}
	wg.Wait()

	// Record outcome in the job state (still inside the running window).
	collectorJob.mu.Lock()
	collectorJob.succeeded = len(prices)
	collectorJob.failed = failed
	collectorJob.mu.Unlock()

	if len(prices) == 0 {
		log.Println("[collector] no price data fetched")
		return nil
	}
	if err := st.upsertPriceBatch(prices); err != nil {
		return err
	}
	log.Printf("[collector] stored %d EOD records for %s (%d failed)", len(prices), date, len(failed))
	return nil
}

// fetchWithRetry calls getStockDetail up to maxAttempts times with exponential
// backoff (1 s, 2 s) between attempts. Returns nil after all retries fail.
func fetchWithRetry(symbol string, maxAttempts int) *StockDetail {
	for i := 0; i < maxAttempts; i++ {
		detail, err := getStockDetail(symbol)
		if err == nil && detail != nil {
			return detail
		}
		if i < maxAttempts-1 {
			wait := time.Duration(1<<i) * time.Second // 1 s, 2 s
			log.Printf("[collector] attempt %d/%d failed for %s (%v), retrying in %s",
				i+1, maxAttempts, symbol, err, wait)
			time.Sleep(wait)
		} else {
			log.Printf("[collector] attempt %d/%d failed for %s (%v)", i+1, maxAttempts, symbol, err)
		}
	}
	return nil
}

// priceFromDetail converts a StockDetail into a DailyPrice for storage.
func priceFromDetail(symbol, date string, d *StockDetail) DailyPrice {
	p := DailyPrice{
		Symbol:    symbol,
		Date:      date,
		Open:      d.Open,
		High:      d.DayHigh,
		Low:       d.DayLow,
		Close:     d.LastPrice,
		PrevClose: d.PreviousClose,
		MarketCap: d.MarketCap,
		PERatio:   d.PERatio,
		PctChange: d.PercentChange,
	}
	if d.Volume != nil {
		v := int64(*d.Volume)
		p.Volume = &v
	}
	return p
}

// backfillSymbol fetches up to 365 days of OHLC history for symbol and
// bulk-inserts into daily_prices. Runs in a goroutine but acquires fetchSem
// before hitting Yahoo Finance to stay within the global concurrency cap.
func backfillSymbol(st *store, symbol string) {
	go func() {
		log.Printf("[backfill] starting for %s", symbol)

		fetchSem <- struct{}{}        // acquire
		records, err := fetchDailyOHLC(symbol, 365)
		<-fetchSem                    // release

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
