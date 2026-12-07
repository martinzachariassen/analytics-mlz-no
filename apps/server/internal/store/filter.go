package store

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Filter narrows statistics to traffic matching Dim Op Value.
type Filter struct {
	Dim   string // one of FilterDims
	Op    string // one of FilterOps
	Value string
}

// Filters is a set of filters combined with AND.
type Filters []Filter

// FilterDims are the dimensions that can be filtered on.
var FilterDims = []string{
	"path", "hostname", "entry", "exit", "referrer", "utm_source", "utm_medium", "utm_campaign",
	"country", "browser", "os", "device", "event",
}

// FilterOps are the supported operators.
var FilterOps = []string{"is", "is_not", "contains"}

// Validate reports the first invalid filter.
func (filters Filters) Validate() error {
	for _, filter := range filters {
		if !slices.Contains(FilterDims, filter.Dim) {
			return fmt.Errorf("unknown filter dimension %q", filter.Dim)
		}
		if !slices.Contains(FilterOps, filter.Op) {
			return fmt.Errorf("unknown filter operator %q", filter.Op)
		}
	}
	return nil
}

// Each dimension maps to its column in the events table. The kind of dimension decides how a
// filter on it applies to the rows of a visit:
//
//   - Visitor dimensions are the same on every row of a visit, so they apply to each row.
//   - Page dimensions apply to each page view when counting page views, and select whole visits
//     ("visits that viewed the page") for visit metrics.
//   - Visit dimensions describe a visit and are taken from its first page view, or its last
//     for exit.
//   - The event dimension selects visits in which the custom event happened.
var (
	visitorColumns = map[string]string{
		"country": "country",
		"browser": "browser",
		"os":      "os",
		"device":  "device",
	}
	pageColumns = map[string]string{
		"path":     "path",
		"hostname": "hostname",
	}
	visitColumns = map[string]string{
		"entry":        "path",
		"exit":         "path",
		"referrer":     "referrer_host",
		"utm_source":   "utm_source",
		"utm_medium":   "utm_medium",
		"utm_campaign": "utm_campaign",
	}
)

// firstOrLast is the aggregate that picks the page view a visit dimension is read from: the
// last one for exit, the first one for everything else.
func firstOrLast(dim string) string {
	if dim == "exit" {
		return "MAX"
	}
	return "MIN"
}

// filterMode says what a page filter selects.
type filterMode int

const (
	// eachPageView keeps only the matching page views. Used to count page views.
	eachPageView filterMode = iota

	// wholeVisits keeps every row of the visits that contain a matching page view. Used for
	// visit metrics such as bounce rate and duration.
	wholeVisits
)

// eventScope is the set of event rows a query looks at: one site, one time range, narrowed by
// filters.
type eventScope struct {
	siteID  string
	period  Range
	filters Filters
}

const inRangeSQL = `site_id = ? AND ts >= ? AND ts < ?`

// rangeArgs ends the range at the current time at the latest: the public demo's database holds
// the traffic of the year ahead, which must not show before its time.
func (scope eventScope) rangeArgs() []any {
	to := scope.period.To
	now := time.Now()
	if to.After(now) {
		to = now
	}
	return []any{scope.siteID, scope.period.From.UnixMilli(), to.UnixMilli()}
}

// where returns a WHERE condition, without the keyword, for the events table.
func (scope eventScope) where(mode filterMode) (string, []any) {
	return scope.whereOn("", mode)
}

// whereOn is where for the events table under an alias, such as "ev".
func (scope eventScope) whereOn(alias string, mode filterMode) (string, []any) {
	prefix := ""
	if alias != "" {
		prefix = alias + "."
	}

	conditions := []string{prefix + "site_id = ? AND " + prefix + "ts >= ? AND " + prefix + "ts < ?"}
	args := scope.rangeArgs()

	for _, filter := range scope.filters {
		condition, conditionArgs := scope.filterCondition(filter, prefix, mode)
		if condition == "" {
			continue
		}
		conditions = append(conditions, condition)
		args = append(args, conditionArgs...)
	}

	return strings.Join(conditions, " AND "), args
}

func (scope eventScope) filterCondition(filter Filter, prefix string, mode filterMode) (string, []any) {
	_, isVisitorDim := visitorColumns[filter.Dim]
	_, isPageDim := pageColumns[filter.Dim]
	_, isVisitDim := visitColumns[filter.Dim]

	switch {
	case isVisitorDim:
		return onEveryRow(filter, prefix)
	case isPageDim && mode == eachPageView:
		return onMatchingPageViews(filter, prefix)
	case isPageDim || filter.Dim == "event":
		return scope.onVisitsContaining(filter, prefix)
	case isVisitDim:
		return scope.onVisitsWhere(filter, prefix)
	default:
		return "", nil
	}
}

func onEveryRow(filter Filter, prefix string) (string, []any) {
	column := prefix + visitorColumns[filter.Dim]
	condition, value := comparison(column, filter.Op, filter.Value)
	return condition, []any{value}
}

func onMatchingPageViews(filter Filter, prefix string) (string, []any) {
	column := prefix + pageColumns[filter.Dim]
	condition, value := comparison(column, filter.Op, filter.Value)
	return prefix + "type = 'pageview' AND " + condition, []any{value}
}

// onVisitsContaining keeps the visits that contain a matching page view or event. With "is
// not", it keeps the visits that contain none.
func (scope eventScope) onVisitsContaining(filter Filter, prefix string) (string, []any) {
	column := pageColumns[filter.Dim]
	eventType := "pageview"
	if filter.Dim == "event" {
		column = "name"
		eventType = "event"
	}

	operator := filter.Op
	membership := "IN"
	if operator == "is_not" {
		operator = "is"
		membership = "NOT IN"
	}

	match, value := comparison(column, operator, filter.Value)
	condition := prefix + "session_id " + membership + " (SELECT session_id FROM events WHERE " +
		inRangeSQL + " AND type = '" + eventType + "' AND " + match + ")"

	args := scope.rangeArgs()
	args = append(args, value)
	return condition, args
}

// onVisitsWhere keeps the visits whose entry page, exit page or source matches.
func (scope eventScope) onVisitsWhere(filter Filter, prefix string) (string, []any) {
	match, value := comparison("v", filter.Op, filter.Value)

	// SQLite returns the other columns from the row holding MIN/MAX(ts).
	condition := prefix + `session_id IN (SELECT session_id FROM (
		SELECT session_id, ` + visitColumns[filter.Dim] + ` AS v, ` + firstOrLast(filter.Dim) + `(ts)
		FROM events WHERE ` + inRangeSQL + ` AND type = 'pageview' GROUP BY session_id) WHERE ` + match + `)`

	args := scope.rangeArgs()
	args = append(args, value)
	return condition, args
}

// comparison returns "column operator ?" and its argument. column must come from a whitelist.
func comparison(column, operator, value string) (string, any) {
	switch operator {
	case "is_not":
		return column + " != ?", value
	case "contains":
		return column + ` LIKE ? ESCAPE '\'`, "%" + escapeLike(value) + "%"
	default:
		return column + " = ?", value
	}
}

func escapeLike(value string) string {
	escaper := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return escaper.Replace(value)
}

func placeholders(count int) string {
	marks := make([]string, count)
	for i := range marks {
		marks[i] = "?"
	}
	return strings.Join(marks, ", ")
}
