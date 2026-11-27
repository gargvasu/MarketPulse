package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"

var httpClient = &http.Client{Timeout: 10 * time.Second}

// crumb cache — module-scoped, refreshed on 401 or expiry.
var (
	crumbMu sync.Mutex
	crumb   struct {
		value  string
		cookie string
		exp    time.Time
	}
)

func getCrumb(forceRefresh bool) (string, string, error) {
	crumbMu.Lock()
	defer crumbMu.Unlock()

	if !forceRefresh && crumb.value != "" && time.Now().Before(crumb.exp) {
		return crumb.value, crumb.cookie, nil
	}

	// Step 1: obtain Yahoo session cookie.
	req, _ := http.NewRequest("GET", "https://fc.yahoo.com", nil)
	req.Header.Set("User-Agent", ua)
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", err
	}
	resp.Body.Close()
	cookie := strings.SplitN(resp.Header.Get("Set-Cookie"), ";", 2)[0]

	// Step 2: exchange cookie for a crumb token.
	req2, _ := http.NewRequest("GET", "https://query1.finance.yahoo.com/v1/test/getcrumb", nil)
	req2.Header.Set("User-Agent", ua)
	req2.Header.Set("Cookie", cookie)
	resp2, err := httpClient.Do(req2)
	if err != nil {
		return "", "", err
	}
	defer resp2.Body.Close()
	body, _ := io.ReadAll(resp2.Body)
	value := strings.TrimSpace(string(body))

	crumb.value = value
	crumb.cookie = cookie
	crumb.exp = time.Now().Add(50 * time.Minute)
	return value, cookie, nil
}

func yahooFetchAuthed(buildURL func(crumb string) string) (*http.Response, error) {
	c, cookie, err := getCrumb(false)
	if err != nil {
		return nil, err
	}
	do := func(c, cookie string) (*http.Response, error) {
		req, _ := http.NewRequest("GET", buildURL(c), nil)
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Cookie", cookie)
		return httpClient.Do(req)
	}
	resp, err := do(c, cookie)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 401 {
		resp.Body.Close()
		c, cookie, err = getCrumb(true)
		if err != nil {
			return nil, err
		}
		return do(c, cookie)
	}
	return resp, nil
}

// yNum decodes Yahoo's dual format: either a plain float or {"raw": 1.23, "fmt": "..."}.
type yNum struct{ V *float64 }

func (y *yNum) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var f float64
	if err := json.Unmarshal(data, &f); err == nil {
		y.V = &f
		return nil
	}
	var obj struct {
		Raw *float64 `json:"raw"`
	}
	_ = json.Unmarshal(data, &obj)
	y.V = obj.Raw
	return nil
}

// StockDetail holds the full set of fields returned by /stock.
type StockDetail struct {
	CompanyName     string
	Currency        string
	LastPrice       *float64
	Change          *float64
	PercentChange   *float64
	PreviousClose   *float64
	Open            *float64
	DayHigh         *float64
	DayLow          *float64
	YearHigh        *float64
	YearLow         *float64
	Volume          *float64
	MarketCap       *float64
	PERatio         *float64
	DividendYield   *float64
	BookValue       *float64
	EPS             *float64
	Sector          string
	Industry        string
	LastUpdateEpoch *float64
}

func getStockDetail(ticker string) (*StockDetail, error) {
	modules := "price,summaryDetail,defaultKeyStatistics,assetProfile"
	resp, err := yahooFetchAuthed(func(c string) string {
		return fmt.Sprintf(
			"https://query1.finance.yahoo.com/v10/finance/quoteSummary/%s?modules=%s&crumb=%s",
			url.PathEscape(ticker), modules, url.QueryEscape(c),
		)
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil
	}

	var payload struct {
		QuoteSummary struct {
			Result []struct {
				Price struct {
					LongName                   string `json:"longName"`
					ShortName                  string `json:"shortName"`
					Currency                   string `json:"currency"`
					RegularMarketPrice         yNum   `json:"regularMarketPrice"`
					RegularMarketChange        yNum   `json:"regularMarketChange"`
					RegularMarketChangePercent yNum   `json:"regularMarketChangePercent"`
					RegularMarketPreviousClose yNum   `json:"regularMarketPreviousClose"`
					RegularMarketOpen          yNum   `json:"regularMarketOpen"`
					RegularMarketDayHigh       yNum   `json:"regularMarketDayHigh"`
					RegularMarketDayLow        yNum   `json:"regularMarketDayLow"`
					RegularMarketVolume        yNum   `json:"regularMarketVolume"`
					MarketCap                  yNum   `json:"marketCap"`
					RegularMarketTime          yNum   `json:"regularMarketTime"`
				} `json:"price"`
				SummaryDetail struct {
					Open             yNum `json:"open"`
					FiftyTwoWeekHigh yNum `json:"fiftyTwoWeekHigh"`
					FiftyTwoWeekLow  yNum `json:"fiftyTwoWeekLow"`
					MarketCap        yNum `json:"marketCap"`
					TrailingPE       yNum `json:"trailingPE"`
					DividendYield    yNum `json:"dividendYield"`
				} `json:"summaryDetail"`
				DefaultKeyStatistics struct {
					BookValue   yNum `json:"bookValue"`
					TrailingEps yNum `json:"trailingEps"`
				} `json:"defaultKeyStatistics"`
				AssetProfile struct {
					Sector   string `json:"sector"`
					Industry string `json:"industry"`
				} `json:"assetProfile"`
			} `json:"result"`
		} `json:"quoteSummary"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	results := payload.QuoteSummary.Result
	if len(results) == 0 || results[0].Price.RegularMarketPrice.V == nil {
		return nil, nil
	}
	r := results[0]

	name := r.Price.LongName
	if name == "" {
		name = r.Price.ShortName
	}
	if name == "" {
		name = ticker
	}

	// Yahoo returns change percent as a decimal (0.01 = 1%), normalise to %.
	var pct *float64
	if r.Price.RegularMarketChangePercent.V != nil {
		v := *r.Price.RegularMarketChangePercent.V * 100
		pct = &v
	}
	var divYield *float64
	if r.SummaryDetail.DividendYield.V != nil {
		v := *r.SummaryDetail.DividendYield.V * 100
		divYield = &v
	}

	open := r.Price.RegularMarketOpen.V
	if open == nil {
		open = r.SummaryDetail.Open.V
	}
	mcap := r.Price.MarketCap.V
	if mcap == nil {
		mcap = r.SummaryDetail.MarketCap.V
	}

	sector := r.AssetProfile.Sector
	if sector == "" {
		sector = "N/A"
	}
	industry := r.AssetProfile.Industry
	if industry == "" {
		industry = "N/A"
	}

	return &StockDetail{
		CompanyName:     name,
		Currency:        r.Price.Currency,
		LastPrice:       r.Price.RegularMarketPrice.V,
		Change:          r.Price.RegularMarketChange.V,
		PercentChange:   pct,
		PreviousClose:   r.Price.RegularMarketPreviousClose.V,
		Open:            open,
		DayHigh:         r.Price.RegularMarketDayHigh.V,
		DayLow:          r.Price.RegularMarketDayLow.V,
		YearHigh:        r.SummaryDetail.FiftyTwoWeekHigh.V,
		YearLow:         r.SummaryDetail.FiftyTwoWeekLow.V,
		Volume:          r.Price.RegularMarketVolume.V,
		MarketCap:       mcap,
		PERatio:         r.SummaryDetail.TrailingPE.V,
		DividendYield:   divYield,
		BookValue:       r.DefaultKeyStatistics.BookValue.V,
		EPS:             r.DefaultKeyStatistics.TrailingEps.V,
		Sector:          sector,
		Industry:        industry,
		LastUpdateEpoch: r.Price.RegularMarketTime.V,
	}, nil
}

// QuoteSummary holds the lighter set of fields returned by /stock/list.
type QuoteSummary struct {
	CompanyName   string
	LastPrice     *float64
	Change        *float64
	PercentChange *float64
	Volume        *float64
	MarketCap     *float64
	PERatio       *float64
}

func getQuoteBatch(tickers []string) (map[string]*QuoteSummary, error) {
	resp, err := yahooFetchAuthed(func(c string) string {
		return fmt.Sprintf(
			"https://query1.finance.yahoo.com/v7/finance/quote?symbols=%s&crumb=%s",
			url.QueryEscape(strings.Join(tickers, ",")), url.QueryEscape(c),
		)
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return map[string]*QuoteSummary{}, nil
	}

	// The batch quote endpoint returns plain floats, not {raw, fmt} objects.
	var payload struct {
		QuoteResponse struct {
			Result []struct {
				Symbol                    string   `json:"symbol"`
				LongName                  string   `json:"longName"`
				ShortName                 string   `json:"shortName"`
				RegularMarketPrice        *float64 `json:"regularMarketPrice"`
				RegularMarketChange       *float64 `json:"regularMarketChange"`
				RegularMarketChangePercent *float64 `json:"regularMarketChangePercent"`
				RegularMarketVolume       *float64 `json:"regularMarketVolume"`
				MarketCap                 *float64 `json:"marketCap"`
				TrailingPE                *float64 `json:"trailingPE"`
			} `json:"result"`
		} `json:"quoteResponse"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return map[string]*QuoteSummary{}, nil
	}

	out := make(map[string]*QuoteSummary, len(payload.QuoteResponse.Result))
	for _, q := range payload.QuoteResponse.Result {
		name := q.LongName
		if name == "" {
			name = q.ShortName
		}
		out[q.Symbol] = &QuoteSummary{
			CompanyName:   name,
			LastPrice:     q.RegularMarketPrice,
			Change:        q.RegularMarketChange,
			PercentChange: q.RegularMarketChangePercent,
			Volume:        q.RegularMarketVolume,
			MarketCap:     q.MarketCap,
			PERatio:       q.TrailingPE,
		}
	}
	return out, nil
}

func searchYahoo(query string) []searchResult {
	u := fmt.Sprintf(
		"https://query1.finance.yahoo.com/v1/finance/search?q=%s&quotesCount=15",
		url.QueryEscape(query),
	)
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", ua)
	resp, err := httpClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		return nil
	}
	defer resp.Body.Close()

	var payload struct {
		Quotes []struct {
			Symbol    string `json:"symbol"`
			LongName  string `json:"longname"`
			ShortName string `json:"shortname"`
			Sector    string `json:"sector"`
			Industry  string `json:"industry"`
		} `json:"quotes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}

	var results []searchResult
	for _, q := range payload.Quotes {
		if !strings.HasSuffix(q.Symbol, ".NS") && !strings.HasSuffix(q.Symbol, ".BO") {
			continue
		}
		name := q.LongName
		if name == "" {
			name = q.ShortName
		}
		clean := strings.TrimSuffix(strings.TrimSuffix(q.Symbol, ".NS"), ".BO")
		sector := q.Sector
		if sector == "" {
			sector = "N/A"
		}
		industry := q.Industry
		if industry == "" {
			industry = "N/A"
		}
		results = append(results, searchResult{
			Symbol:      clean,
			CompanyName: name,
			Sector:      sector,
			Industry:    industry,
			Source:      "yahoo",
		})
	}
	return results
}

func searchYahooDirect(query string) []searchResult {
	sym := strings.ToUpper(strings.ReplaceAll(query, " ", ""))
	if sym == "" {
		return nil
	}
	detail, err := getStockDetail(sym + ".NS")
	if err != nil || detail == nil {
		return nil
	}
	return []searchResult{{
		Symbol:      sym,
		CompanyName: detail.CompanyName,
		Sector:      detail.Sector,
		Industry:    detail.Industry,
		Source:      "yahoo_direct",
	}}
}

// OHLCRecord is one day of OHLC data returned by the Yahoo chart API.
type OHLCRecord struct {
	Date      string  // "YYYY-MM-DD" in IST
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    int64
}

// fetchDailyOHLC retrieves up to `days` calendar days of daily OHLC data for
// symbol using the Yahoo Finance chart endpoint. Used for initial backfill when
// a symbol is first added to tracking.
func fetchDailyOHLC(symbol string, days int) ([]OHLCRecord, error) {
	rangePeriod := "1y"
	if days <= 30 {
		rangePeriod = "1mo"
	} else if days <= 90 {
		rangePeriod = "3mo"
	} else if days <= 180 {
		rangePeriod = "6mo"
	}

	resp, err := yahooFetchAuthed(func(c string) string {
		return fmt.Sprintf(
			"https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=1d&range=%s&crumb=%s",
			url.PathEscape(symbol), rangePeriod, url.QueryEscape(c),
		)
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, nil
	}

	var payload struct {
		Chart struct {
			Result []struct {
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Open   []*float64 `json:"open"`
						High   []*float64 `json:"high"`
						Low    []*float64 `json:"low"`
						Close  []*float64 `json:"close"`
						Volume []*int64   `json:"volume"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	if len(payload.Chart.Result) == 0 {
		return nil, nil
	}

	res := payload.Chart.Result[0]
	quotes := res.Indicators.Quote
	if len(quotes) == 0 {
		return nil, nil
	}
	q := quotes[0]

	loc, _ := time.LoadLocation("Asia/Kolkata")
	var records []OHLCRecord
	for i, ts := range res.Timestamp {
		if i >= len(q.Open) || q.Open[i] == nil || q.Close[i] == nil {
			continue
		}
		date := time.Unix(ts, 0).In(loc).Format("2006-01-02")
		var vol int64
		if i < len(q.Volume) && q.Volume[i] != nil {
			vol = *q.Volume[i]
		}
		rec := OHLCRecord{
			Date:   date,
			Open:   derefF(q.Open[i]),
			High:   derefF(q.High[i]),
			Low:    derefF(q.Low[i]),
			Close:  derefF(q.Close[i]),
			Volume: vol,
		}
		records = append(records, rec)
	}
	return records, nil
}

func derefF(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}

// tryNseAutocomplete is best-effort: NSE's Akamai WAF blocks datacenter IPs.
func tryNseAutocomplete(query string) []searchResult {
	nseHeaders := map[string]string{
		"User-Agent":       ua,
		"Accept":           "*/*",
		"Accept-Language":  "en-US,en;q=0.9",
		"Referer":          "https://www.nseindia.com/",
		"X-Requested-With": "XMLHttpRequest",
	}
	setHeaders := func(req *http.Request) {
		for k, v := range nseHeaders {
			req.Header.Set(k, v)
		}
	}

	ctx1, cancel1 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel1()
	req, _ := http.NewRequestWithContext(ctx1, "GET", "https://www.nseindia.com", nil)
	setHeaders(req)
	homeResp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer homeResp.Body.Close()
	cookie := strings.SplitN(homeResp.Header.Get("Set-Cookie"), ";", 2)[0]

	time.Sleep(1 * time.Second)

	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	apiURL := fmt.Sprintf("https://www.nseindia.com/api/search/autocomplete?q=%s", url.QueryEscape(query))
	req2, _ := http.NewRequestWithContext(ctx2, "GET", apiURL, nil)
	setHeaders(req2)
	req2.Header.Set("Cookie", cookie)

	resp, err := httpClient.Do(req2)
	if err != nil || resp.StatusCode != 200 {
		return nil
	}
	defer resp.Body.Close()

	var payload struct {
		Symbols []struct {
			Symbol        string `json:"symbol"`
			SymbolInfo    string `json:"symbol_info"`
			ResultSubType string `json:"result_sub_type"`
			ListingDate   string `json:"listing_date"`
		} `json:"symbols"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}

	var results []searchResult
	for _, item := range payload.Symbols {
		if item.ResultSubType != "equity" {
			continue
		}
		results = append(results, searchResult{
			Symbol:      item.Symbol,
			CompanyName: item.SymbolInfo,
			ListingDate: item.ListingDate,
			Source:      "nse_api",
		})
	}
	return results
}
