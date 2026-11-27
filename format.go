package main

import (
	"math"
	"strings"
)

// nseSymbols is an in-memory lookup of common company names → NSE ticker symbols.
var nseSymbols = map[string]string{
	"indian oil":          "IOC",
	"ioc":                 "IOC",
	"reliance":            "RELIANCE",
	"reliance industries": "RELIANCE",
	"tcs":                 "TCS",
	"tata consultancy":    "TCS",
	"infosys":             "INFY",
	"infy":                "INFY",
	"hdfc bank":           "HDFCBANK",
	"hdfc":                "HDFCBANK",
	"icici bank":          "ICICIBANK",
	"icici":               "ICICIBANK",
	"itc":                 "ITC",
	"bharti airtel":       "BHARTIARTL",
	"airtel":              "BHARTIARTL",
	"sbi":                 "SBIN",
	"state bank":          "SBIN",
	"wipro":               "WIPRO",
	"hindustan unilever":  "HINDUNILVR",
	"hul":                 "HINDUNILVR",
	"maruti":              "MARUTI",
	"maruti suzuki":       "MARUTI",
	"asian paints":        "ASIANPAINT",
	"bajaj finance":       "BAJFINANCE",
	"titan":               "TITAN",
	"larsen toubro":       "LT",
	"lt":                  "LT",
	"ongc":                "ONGC",
	"ntpc":                "NTPC",
	"power grid":          "POWERGRID",
	"coal india":          "COALINDIA",
	"adani":               "ADANIENT",
	"adani enterprises":   "ADANIENT",
	"sun pharma":          "SUNPHARMA",
	"dr reddy":            "DRREDDY",
	"cipla":               "CIPLA",
	"mahindra":            "M&M",
	"m&m":                 "M&M",
}

// searchResult is shared by all search sources (cache, NSE, Yahoo).
type searchResult struct {
	Symbol      string `json:"symbol"`
	CompanyName string `json:"company_name"`
	Sector      string `json:"sector,omitempty"`
	Industry    string `json:"industry,omitempty"`
	MatchType   string `json:"match_type,omitempty"`
	ListingDate string `json:"listing_date,omitempty"`
	Source      string `json:"source,omitempty"`
	APIURL      string `json:"api_url,omitempty"`
	NSEURL      string `json:"nse_url,omitempty"`
	BSEURL      string `json:"bse_url,omitempty"`
}

type valWithUnit struct {
	Value any    `json:"value"`
	Unit  string `json:"unit"`
}

func round2(n float64) float64 { return math.Round(n*100) / 100 }

func formatCurrency(v *float64, withUnit bool) any {
	if v == nil {
		if withUnit {
			return valWithUnit{"N/A", "INR"}
		}
		return "N/A"
	}
	r := round2(*v)
	if withUnit {
		return valWithUnit{r, "INR"}
	}
	return r
}

func formatMarketCap(v *float64, withUnit bool) any {
	if v == nil {
		if withUnit {
			return valWithUnit{"N/A", "INR"}
		}
		return "N/A"
	}
	n := *v
	if !withUnit {
		return round2(n)
	}
	switch {
	case n >= 1e7:
		return valWithUnit{round2(n / 1e7), "Crores INR"}
	case n >= 1e5:
		return valWithUnit{round2(n / 1e5), "Lakhs INR"}
	default:
		return valWithUnit{round2(n), "INR"}
	}
}

func formatVolume(v *float64, withUnit bool) any {
	if v == nil {
		if withUnit {
			return valWithUnit{"N/A", "Shares"}
		}
		return "N/A"
	}
	n := math.Trunc(*v)
	if !withUnit {
		return int64(n)
	}
	switch {
	case n >= 1e7:
		return valWithUnit{round2(n / 1e7), "Crores Shares"}
	case n >= 1e5:
		return valWithUnit{round2(n / 1e5), "Lakhs Shares"}
	default:
		return valWithUnit{int64(n), "Shares"}
	}
}

func formatPercentage(v *float64, withUnit bool) any {
	if v == nil {
		if withUnit {
			return valWithUnit{"N/A", "%"}
		}
		return "N/A"
	}
	r := round2(*v)
	if withUnit {
		return valWithUnit{r, "%"}
	}
	return r
}

func formatRatio(v *float64, withUnit bool) any {
	if v == nil || *v == 0 {
		if withUnit {
			return valWithUnit{"N/A", "x"}
		}
		return "N/A"
	}
	r := round2(*v)
	if withUnit {
		return valWithUnit{r, "x"}
	}
	return r
}

func determineExchange(input string) (symbol, suffix string) {
	s := strings.ToUpper(strings.TrimSpace(input))
	switch {
	case strings.HasSuffix(s, ".NS"):
		return s[:len(s)-3], ".NS"
	case strings.HasSuffix(s, ".BO"):
		return s[:len(s)-3], ".BO"
	default:
		return s, ".NS"
	}
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func searchInCache(query string) []searchResult {
	q := strings.ToLower(strings.TrimSpace(query))
	if sym, ok := nseSymbols[q]; ok {
		return []searchResult{{Symbol: sym, CompanyName: query, MatchType: "exact", Source: "cache"}}
	}
	var results []searchResult
	for key, sym := range nseSymbols {
		if strings.Contains(q, key) || strings.Contains(key, q) {
			results = append(results, searchResult{
				Symbol:      sym,
				CompanyName: titleCase(key),
				MatchType:   "partial",
				Source:      "cache",
			})
		}
	}
	return results
}
