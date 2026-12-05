package api

import (
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// countColumn names what BreakdownRow.Count counts for every dimension in store.Dimensions.
// Dimensions that count visits map to "": they get no count column, because the visits
// column says the same.
var countColumn = map[string]string{
	"path":     "pageviews",
	"hostname": "pageviews",
	"event":    "events",
	"prop":     "events",
	"prop_key": "events",

	"entry": "", "exit": "", "referrer": "", "utm_source": "", "utm_medium": "", "utm_campaign": "",
	"country": "", "browser": "", "os": "", "device": "",
}

// bom makes Excel read the file as UTF-8 instead of the system code page.
const bom = "\uFEFF"

const (
	ratioDecimals   = 4
	secondsDecimals = 1
)

// csvFile is an export before it is written: the part of the file name that says what it
// holds, its records, and whether the limit cut rows off.
type csvFile struct {
	name      string
	records   [][]string
	truncated bool
}

// export writes a breakdown or a time series as CSV, with the same period, filter and
// compare parameters as breakdown and stats. Breakdowns default to 1000 rows and include
// visit metrics where the dimension has them; X-Truncated: true says more rows existed.
func (a *API) export(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	format := values.Get("format")
	if format != "" && format != "csv" {
		httpx.Error(w, http.StatusBadRequest, "format must be csv")
		return
	}
	q, ok := a.parseQuery(w, r)
	if !ok {
		return
	}

	var file csvFile
	switch values.Get("what") {
	case "breakdown":
		file, ok = a.breakdownFile(w, r, site.ID, q, values)
	case "timeseries":
		file, ok = a.timeseriesFile(w, r, site.ID, q)
	default:
		httpx.Error(w, http.StatusBadRequest, "what must be breakdown or timeseries")
		return
	}
	if !ok {
		return
	}

	// The domain is a normalised hostname and the dates are YYYY-MM-DD, so the name needs
	// no quoting beyond the surrounding quotes.
	filename := fmt.Sprintf("%s-%s-%s-%s.csv", site.Domain, file.name, q.From, q.To)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if file.truncated {
		w.Header().Set("X-Truncated", "true")
	}
	_, _ = io.WriteString(w, bom)
	csvWriter := csv.NewWriter(w)
	_ = csvWriter.WriteAll(file.records)
}

// breakdownFile reads the breakdown parameters and runs it with visit metrics. On failure it
// has written the response and returns false.
func (a *API) breakdownFile(w http.ResponseWriter, r *http.Request, siteID string, q query, values url.Values) (csvFile, bool) {
	req, err := parseBreakdown(values, q, store.MaxBreakdownLimit)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return csvFile{}, false
	}
	req.full = req.dim != "prop" && req.dim != "prop_key"

	// One extra row tells whether the limit cut the list short.
	limit := req.opt.Limit
	req.opt.Limit++
	rows, ok := a.breakdownRows(w, r, siteID, q, req)
	if !ok {
		return csvFile{}, false
	}

	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	file := csvFile{
		name:      req.dim,
		records:   breakdownCSV(req, rows, q.compare != ""),
		truncated: truncated,
	}
	return file, true
}

// timeseriesFile runs the time series and its comparison. On failure it has written the
// response and returns false.
func (a *API) timeseriesFile(w http.ResponseWriter, r *http.Request, siteID string, q query) (csvFile, bool) {
	series, previous, ok := a.timeseries(w, r, siteID, q)
	if !ok {
		return csvFile{}, false
	}
	file := csvFile{
		name:    "timeseries",
		records: timeseriesCSV(series, previous),
	}
	return file, true
}

func breakdownCSV(req breakdownRequest, rows []store.BreakdownRow, compare bool) [][]string {
	count := countColumn[req.dim]
	header := []string{req.dim, "visitors"}
	if count != "" {
		header = append(header, count)
	}
	if req.full {
		header = append(header, "visits", "bounce_rate", "avg_duration_seconds")
	}
	if compare {
		header = append(header, "previous_visitors")
	}

	out := make([][]string, 0, 1+len(rows))
	out = append(out, header)
	for _, row := range rows {
		record := []string{cell(row.Value), strconv.FormatInt(row.Visitors, 10)}
		if count != "" {
			record = append(record, strconv.FormatInt(row.Count, 10))
		}
		if req.full {
			record = append(record,
				strconv.FormatInt(deref(row.Visits), 10),
				ratio(deref(row.BounceRate)),
				seconds(deref(row.AvgDuration)))
		}
		if compare {
			record = append(record, strconv.FormatInt(deref(row.PreviousVisitors), 10))
		}
		out = append(out, record)
	}
	return out
}

func timeseriesCSV(series, prev []store.Bucket) [][]string {
	header := []string{"start", "pageviews", "visitors", "visits", "bounce_rate", "avg_duration_seconds"}
	if prev != nil {
		header = append(header, "previous_start", "previous_pageviews", "previous_visitors",
			"previous_visits", "previous_bounce_rate", "previous_avg_duration_seconds")
	}
	out := make([][]string, 0, 1+len(series))
	out = append(out, header)
	for i, bucket := range series {
		record := bucketCSV(bucket)
		if prev != nil {
			record = append(record, bucketCSV(prev[i])...)
		}
		out = append(out, record)
	}
	return out
}

func bucketCSV(bucket store.Bucket) []string {
	start := ""
	if !bucket.Start.IsZero() {
		start = bucket.Start.Format(time.RFC3339)
	}
	return []string{
		start,
		strconv.FormatInt(bucket.Pageviews, 10),
		strconv.FormatInt(bucket.Visitors, 10),
		strconv.FormatInt(bucket.Visits, 10),
		ratio(bucket.BounceRate),
		seconds(bucket.AvgDuration),
	}
}

const (
	// formulaStarts are the first characters that make a spreadsheet read a cell as a formula.
	formulaStarts = "=+-@\t\r"
	// nonDecimalNumberChars mark what ParseFloat accepts but a spreadsheet does not read as a
	// number: hex floats, Inf, NaN and underscores.
	nonDecimalNumberChars = "xXpPiInN_"
)

// cell prefixes values that would start a formula with an apostrophe, so paths, referrers and
// event names sent by any browser cannot run when the file is opened (CSV injection). Plain
// numbers such as -1 are left alone, since a spreadsheet reads them as numbers.
func cell(value string) string {
	if value == "" || !strings.ContainsRune(formulaStarts, rune(value[0])) {
		return value
	}
	_, err := strconv.ParseFloat(value, 64)
	isPlainNumber := err == nil && !strings.ContainsAny(value, nonDecimalNumberChars)
	if isPlainNumber {
		return value
	}
	return "'" + value
}

func ratio(fraction float64) string {
	return strconv.FormatFloat(fraction, 'f', ratioDecimals, 64)
}

func seconds(duration float64) string {
	return strconv.FormatFloat(duration, 'f', secondsDecimals, 64)
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
