package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/httpx"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

const (
	maxFilters             = 10
	defaultBreakdownLimit  = 10
	realtimeWindow         = 5 * time.Minute
	realtimeMinutes        = 30
	realtimeBreakdownLimit = 10
)

// parseFilters reads repeated f=dim:op:value parameters.
func parseFilters(q url.Values) (store.Filters, error) {
	var filters store.Filters
	for _, raw := range q["f"] {
		dim, rest, hasOp := strings.Cut(raw, ":")
		op, value, hasValue := strings.Cut(rest, ":")
		if !hasOp || !hasValue {
			return nil, fmt.Errorf("filter %q must be dim:op:value", raw)
		}
		filters = append(filters, store.Filter{Dim: dim, Op: op, Value: value})
	}
	if len(filters) > maxFilters {
		return nil, fmt.Errorf("at most %d filters", maxFilters)
	}
	return filters, filters.Validate()
}

// query is the common part of a stats request.
type query struct {
	period
	filters store.Filters
	compare string
}

// parseQuery reads the period, filters and comparison of a stats request. On a bad request it
// has written the response and returns false.
func (a *API) parseQuery(w http.ResponseWriter, r *http.Request) (query, bool) {
	values := r.URL.Query()

	period, err := parsePeriod(values, a.now())
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return query{}, false
	}
	filters, err := parseFilters(values)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return query{}, false
	}
	compare, err := parseCompare(values)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return query{}, false
	}

	return query{period: period, filters: filters, compare: compare}, true
}

type statsResponse struct {
	Period     periodJSON     `json:"period"`
	Summary    store.Summary  `json:"summary"`
	Previous   store.Summary  `json:"previous"` // the comparison period (default: the one immediately before)
	Timeseries []store.Bucket `json:"timeseries"`
	// Set when compare is given: the comparison period's buckets, aligned by
	// index with timeseries (cut or padded to the same length).
	PreviousTimeseries []store.Bucket `json:"previous_timeseries,omitempty"`
	Compare            *periodJSON    `json:"compare,omitempty"`
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	q, ok := a.parseQuery(w, r)
	if !ok {
		return
	}
	ctx := r.Context()

	summary, err := a.Store.Summary(ctx, site.ID, q.timeRange(), q.filters)
	if err != nil {
		a.internal(w, "summary", err)
		return
	}
	previous, err := a.Store.Summary(ctx, site.ID, q.comparedRange(q.compare), q.filters)
	if err != nil {
		a.internal(w, "previous summary", err)
		return
	}
	series, previousSeries, ok := a.timeseries(w, r, site.ID, q)
	if !ok {
		return
	}

	response := statsResponse{
		Period:     q.json(),
		Summary:    summary,
		Previous:   previous,
		Timeseries: series,
	}
	if q.compare != "" {
		comparedPeriod := q.comparison(q.compare).json()
		response.PreviousTimeseries = previousSeries
		response.Compare = &comparedPeriod
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

func (a *API) breakdown(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	q, ok := a.parseQuery(w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	req, err := parseBreakdown(values, q, defaultBreakdownLimit)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	metrics := values.Get("metrics")
	if metrics != "" && metrics != "full" {
		httpx.Error(w, http.StatusBadRequest, "metrics must be full")
		return
	}
	req.full = metrics == "full"
	rows, ok := a.breakdownRows(w, r, site.ID, q, req)
	if !ok {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rows)
}

// breakdownRequest is a parsed breakdown: the dimension, its options and whether to add
// visit metrics.
type breakdownRequest struct {
	dim  string
	opt  store.BreakdownOptions
	full bool
}

// parseBreakdown reads dim, event, key and limit (default limit when absent).
func parseBreakdown(v url.Values, q query, limit int) (breakdownRequest, error) {
	req := breakdownRequest{
		opt: store.BreakdownOptions{
			Event:   v.Get("event"),
			PropKey: v.Get("key"),
			Limit:   limit,
			Filters: q.filters,
		},
	}
	// The dimension is taken from the whitelist rather than the request, so the string that
	// reaches the SQL builder is never user input.
	index := slices.Index(store.Dimensions, v.Get("dim"))
	if index < 0 {
		return req, errors.New("unknown dim")
	}
	req.dim = store.Dimensions[index]

	if req.dim == "prop" && (req.opt.Event == "" || req.opt.PropKey == "") {
		return req, errors.New("dim=prop requires event and key")
	}
	if req.dim == "prop_key" && req.opt.Event == "" {
		return req, errors.New("dim=prop_key requires event")
	}

	rawLimit := v.Get("limit")
	if rawLimit == "" {
		return req, nil
	}
	limit, err := strconv.Atoi(rawLimit)
	if err != nil || limit < 1 || limit > store.MaxBreakdownLimit {
		return req, fmt.Errorf("limit must be 1-%d", store.MaxBreakdownLimit)
	}
	req.opt.Limit = limit
	return req, nil
}

// breakdownRows runs a breakdown with its visit metrics and comparison. On failure it has
// written the response and returns false.
func (a *API) breakdownRows(w http.ResponseWriter, r *http.Request, siteID string, q query, req breakdownRequest) ([]store.BreakdownRow, bool) {
	ctx := r.Context()
	rows, err := a.Store.Breakdown(ctx, siteID, q.timeRange(), req.dim, req.opt)
	if err != nil {
		a.internal(w, "breakdown", err)
		return nil, false
	}

	if req.full {
		err := a.Store.VisitMetrics(ctx, siteID, q.timeRange(), req.dim, q.filters, rows)
		if err != nil {
			a.internal(w, "visit metrics", err)
			return nil, false
		}
	}

	if q.compare == "" || len(rows) == 0 {
		return rows, true
	}
	err = a.addPreviousVisitors(ctx, siteID, q, req, rows)
	if err != nil {
		a.internal(w, "previous breakdown", err)
		return nil, false
	}
	return rows, true
}

// addPreviousVisitors sets, on each row, the visitors its value had in the comparison period.
func (a *API) addPreviousVisitors(ctx context.Context, siteID string, q query, req breakdownRequest, rows []store.BreakdownRow) error {
	options := req.opt
	options.Limit = len(rows)
	for _, row := range rows {
		options.Values = append(options.Values, row.Value)
	}

	previousRows, err := a.Store.Breakdown(ctx, siteID, q.comparedRange(q.compare), req.dim, options)
	if err != nil {
		return err
	}

	previousVisitors := make(map[string]int64, len(previousRows))
	for _, row := range previousRows {
		previousVisitors[row.Value] = row.Visitors
	}
	for i := range rows {
		visitors := previousVisitors[rows[i].Value]
		rows[i].PreviousVisitors = &visitors
	}
	return nil
}

// timeseries returns the period's buckets in its time zone and, when comparing, the
// comparison period's buckets aligned by index (cut or padded to the same length). On
// failure it has written the response and returns false.
func (a *API) timeseries(w http.ResponseWriter, r *http.Request, siteID string, q query) (series, prev []store.Bucket, ok bool) {
	ctx := r.Context()
	series, err := a.Store.Timeseries(ctx, siteID, q.bounds(), q.filters)
	if err != nil {
		a.internal(w, "timeseries", err)
		return nil, nil, false
	}
	for i := range series {
		series[i].Start = series[i].Start.In(q.loc)
	}
	if q.compare == "" {
		return series, nil, true
	}
	compared, err := a.Store.Timeseries(ctx, siteID, q.comparison(q.compare).bounds(), q.filters)
	if err != nil {
		a.internal(w, "previous timeseries", err)
		return nil, nil, false
	}

	prev = make([]store.Bucket, len(series))
	for i := range prev {
		if i >= len(compared) {
			break
		}
		prev[i] = compared[i]
		prev[i].Start = compared[i].Start.In(q.loc)
	}
	return series, prev, true
}

type heatmapResponse struct {
	// Visitors and Pageviews are indexed [weekday][hour], Monday first, in
	// the period's time zone. Visitors are distinct per hour, summed.
	Visitors  [7][24]int64 `json:"visitors"`
	Pageviews [7][24]int64 `json:"pageviews"`
}

func (a *API) heatmap(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	q, ok := a.parseQuery(w, r)
	if !ok {
		return
	}
	counts, err := a.Store.Histogram(r.Context(), site.ID, q.timeRange(), q.filters, time.Hour)
	if err != nil {
		a.internal(w, "heatmap", err)
		return
	}

	var response heatmapResponse
	for _, count := range counts {
		local := count.Start.In(q.loc)
		day := mondayFirstIndex(local.Weekday())
		hour := local.Hour()
		response.Visitors[day][hour] += count.Visitors
		response.Pageviews[day][hour] += count.Pageviews
	}
	httpx.WriteJSON(w, http.StatusOK, response)
}

type realtimeResponse struct {
	Visitors int64 `json:"visitors"` // last 5 minutes
	// Distinct visitors in the last 30 minutes, which the lists' shares are measured against.
	RecentVisitors *int64 `json:"recent_visitors"`
	// One entry per minute for the last 30 minutes, oldest first.
	Minutes   []minuteJSON         `json:"minutes"`
	Pages     []store.BreakdownRow `json:"pages"`
	Referrers []store.BreakdownRow `json:"referrers"`
	Countries []store.BreakdownRow `json:"countries"`
}

type minuteJSON struct {
	T         time.Time `json:"t"`
	Visitors  int64     `json:"visitors"`
	Pageviews int64     `json:"pageviews"`
}

func (a *API) realtime(w http.ResponseWriter, r *http.Request) {
	site, ok := a.site(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now := a.now()

	visitors, err := a.Store.CurrentVisitors(ctx, site.ID, now.Add(-realtimeWindow), now)
	if err != nil {
		a.internal(w, "realtime", err)
		return
	}
	response := realtimeResponse{Visitors: visitors}
	if r.URL.Query().Get("detail") == "" {
		httpx.WriteJSON(w, http.StatusOK, response)
		return
	}

	end := now.Truncate(time.Minute).Add(time.Minute)
	lastMinutes := store.Range{From: end.Add(-realtimeMinutes * time.Minute), To: end}

	response.Minutes, err = a.minuteCounts(ctx, site.ID, lastMinutes)
	if err != nil {
		a.internal(w, "realtime minutes", err)
		return
	}

	summary, err := a.Store.Summary(ctx, site.ID, lastMinutes, nil)
	if err != nil {
		a.internal(w, "realtime summary", err)
		return
	}
	response.RecentVisitors = &summary.Visitors

	top := store.BreakdownOptions{Limit: realtimeBreakdownLimit}
	response.Pages, err = a.Store.Breakdown(ctx, site.ID, lastMinutes, "path", top)
	if err != nil {
		a.internal(w, "realtime path", err)
		return
	}
	response.Referrers, err = a.Store.Breakdown(ctx, site.ID, lastMinutes, "referrer", top)
	if err != nil {
		a.internal(w, "realtime referrer", err)
		return
	}
	response.Countries, err = a.Store.Breakdown(ctx, site.ID, lastMinutes, "country", top)
	if err != nil {
		a.internal(w, "realtime country", err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, response)
}

// minuteCounts returns realtimeMinutes entries, one per minute from the start of lastMinutes,
// oldest first, including the minutes without traffic.
func (a *API) minuteCounts(ctx context.Context, siteID string, lastMinutes store.Range) ([]minuteJSON, error) {
	counts, err := a.Store.Histogram(ctx, siteID, lastMinutes, nil, time.Minute)
	if err != nil {
		return nil, err
	}

	minutes := make([]minuteJSON, realtimeMinutes)
	for i := range minutes {
		minutes[i].T = lastMinutes.From.Add(time.Duration(i) * time.Minute).UTC()
	}
	for _, count := range counts {
		index := int(count.Start.Sub(lastMinutes.From) / time.Minute)
		if index < 0 || index >= realtimeMinutes {
			continue
		}
		minutes[index].Visitors = count.Visitors
		minutes[index].Pageviews = count.Pageviews
	}
	return minutes, nil
}
