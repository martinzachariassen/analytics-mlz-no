package store

import (
	"context"
	"fmt"
)

// BreakdownRow is one value of a dimension.
type BreakdownRow struct {
	Value    string `json:"value"`
	Visitors int64  `json:"visitors"`
	// Count is page views (path, hostname), visits (sources, entry and exit
	// pages, tech, country) or events (event, prop).
	Count int64 `json:"count"`

	// Set by VisitMetrics (metrics=full): visits that include the value.
	Visits      *int64   `json:"visits,omitempty"`
	BounceRate  *float64 `json:"bounce_rate,omitempty"`
	AvgDuration *float64 `json:"avg_duration,omitempty"`
	// Set by the API when comparing: visitors in the previous period.
	PreviousVisitors *int64 `json:"previous_visitors,omitempty"`
}

// Dimensions supported by Breakdown.
var Dimensions = []string{
	"path", "entry", "exit", "hostname", "referrer", "utm_source", "utm_medium", "utm_campaign",
	"country", "browser", "os", "device", "event", "prop_key", "prop",
}

// MaxBreakdownLimit is the most rows a client may ask a breakdown for. Breakdown itself
// returns one row more, so a caller can tell whether the limit cut the list short.
const MaxBreakdownLimit = 1000

// BreakdownOptions narrows a breakdown.
type BreakdownOptions struct {
	Event   string // required for "prop" and "prop_key": event name
	PropKey string // required for "prop": property key
	Limit   int    // 10 when zero, at most MaxBreakdownLimit+1
	Filters Filters
	Values  []string // if set, only these values are returned
}

// Breakdown returns the top values of a dimension. dim must be one of Dimensions.
func (s *Store) Breakdown(ctx context.Context, siteID string, r Range, dim string, opt BreakdownOptions) ([]BreakdownRow, error) {
	scope := eventScope{siteID: siteID, period: r, filters: opt.Filters}

	query, args, err := breakdownQuery(scope, dim, opt)
	if err != nil {
		return nil, err
	}

	if len(opt.Values) > 0 {
		query = `SELECT * FROM (` + query + `) WHERE value IN (` + placeholders(len(opt.Values)) + `)`
		for _, value := range opt.Values {
			args = append(args, value)
		}
	}
	query += ` ORDER BY 2 DESC, 3 DESC, 1 LIMIT ?`
	args = append(args, breakdownLimit(opt.Limit))

	rows, err := s.rdb.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := []BreakdownRow{}
	for rows.Next() {
		var row BreakdownRow
		err := rows.Scan(&row.Value, &row.Visitors, &row.Count)
		if err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func breakdownLimit(requested int) int {
	if requested <= 0 {
		return 10
	}
	if requested > MaxBreakdownLimit+1 {
		return MaxBreakdownLimit + 1
	}
	return requested
}

// breakdownQuery returns a query with the columns value, visitors and count.
func breakdownQuery(scope eventScope, dim string, opt BreakdownOptions) (string, []any, error) {
	switch dim {
	case "path", "hostname":
		query, args := pageBreakdown(scope, dim)
		return query, args, nil
	case "entry", "exit", "referrer", "utm_source", "utm_medium", "utm_campaign":
		query, args := visitBreakdown(scope, dim)
		return query, args, nil
	case "country", "browser", "os", "device":
		query, args := visitorBreakdown(scope, dim)
		return query, args, nil
	case "event":
		query, args := eventBreakdown(scope)
		return query, args, nil
	case "prop_key", "prop":
		return propBreakdown(scope, dim, opt)
	default:
		return "", nil, fmt.Errorf("unknown dimension %q", dim)
	}
}

// pageBreakdown counts page views.
func pageBreakdown(scope eventScope, dim string) (string, []any) {
	where, args := scope.where(eachPageView)
	query := `SELECT ` + dim + ` AS value, COUNT(DISTINCT visitor_id), COUNT(*)
		FROM events WHERE ` + where + ` AND type = 'pageview' GROUP BY 1`
	return query, args
}

// visitBreakdown counts visits, each attributed to its first page view, or its last for exit.
// SQLite returns the other columns from the row holding MIN/MAX(ts) ("bare columns" in
// aggregates).
func visitBreakdown(scope eventScope, dim string) (string, []any) {
	where, args := scope.where(wholeVisits)
	query := `SELECT ` + visitColumns[dim] + ` AS value, COUNT(DISTINCT visitor_id), COUNT(*) FROM (
		SELECT session_id, visitor_id, path, referrer_host, utm_source, utm_medium, utm_campaign, ` + firstOrLast(dim) + `(ts)
		FROM events WHERE ` + where + ` AND type = 'pageview' GROUP BY session_id)
		GROUP BY 1`
	return query, args
}

// visitorBreakdown counts visits.
func visitorBreakdown(scope eventScope, dim string) (string, []any) {
	where, args := scope.where(wholeVisits)
	query := `SELECT ` + dim + ` AS value, COUNT(DISTINCT visitor_id), COUNT(DISTINCT session_id)
		FROM events WHERE ` + where + ` GROUP BY 1`
	return query, args
}

// eventBreakdown counts custom events by name.
func eventBreakdown(scope eventScope) (string, []any) {
	where, args := scope.where(wholeVisits)
	query := `SELECT name AS value, COUNT(DISTINCT visitor_id), COUNT(*)
		FROM events WHERE ` + where + ` AND type = 'event' GROUP BY 1`
	return query, args
}

// propBreakdown counts the property keys of one custom event ("prop_key"), or the values of one
// of its keys ("prop").
func propBreakdown(scope eventScope, dim string, opt BreakdownOptions) (string, []any, error) {
	if opt.Event == "" || (dim == "prop" && opt.PropKey == "") {
		return "", nil, fmt.Errorf("%s breakdown requires event", dim)
	}

	where, args := scope.where(wholeVisits)
	args = append(args, opt.Event)

	column := "p.key"
	keyCondition := ""
	if dim == "prop" {
		column = "p.value"
		keyCondition = " AND p.key = ?"
		args = append(args, opt.PropKey)
	}

	query := `SELECT ` + column + ` AS value, COUNT(DISTINCT e.visitor_id), COUNT(*)
		FROM (SELECT id, visitor_id FROM events WHERE ` + where + ` AND type = 'event' AND name = ?) e
		JOIN event_props p ON p.event_id = e.id WHERE 1 = 1` + keyCondition + `
		GROUP BY 1`
	return query, args, nil
}

// VisitMetrics adds visit metrics (visits, bounce rate, average duration) to
// breakdown rows. For page dimensions a visit counts when it included the
// page; for event, when the event happened in it. Prop dimensions are left as is.
func (s *Store) VisitMetrics(ctx context.Context, siteID string, r Range, dim string, f Filters, rows []BreakdownRow) error {
	if len(rows) == 0 || dim == "prop" || dim == "prop_key" {
		return nil
	}

	column, keep, err := visitMetricsColumns(dim)
	if err != nil {
		return err
	}

	scope := eventScope{siteID: siteID, period: r, filters: f}
	where, args := scope.where(wholeVisits)
	for _, row := range rows {
		args = append(args, row.Value)
	}

	// One pass: window functions give every row its visit's page views and
	// duration, then each (visit, value) pair is counted once.
	// #nosec G202 -- where, column and keep are built from whitelisted columns; values are placeholders.
	result, err := s.rdb.QueryContext(ctx,
		`SELECT value, COUNT(*), COALESCE(SUM(pv <= 1), 0), COALESCE(AVG(dur), 0) FROM (
		   SELECT DISTINCT session_id, value, pv, dur FROM (
		     SELECT session_id, `+column+` AS value, (`+keep+`) AS keep,
		       SUM(type = 'pageview') OVER w AS pv, MAX(ts) OVER w - MIN(ts) OVER w AS dur
		     FROM events WHERE `+where+` WINDOW w AS (PARTITION BY session_id))
		   WHERE keep AND value IN (`+placeholders(len(rows))+`))
		 GROUP BY 1`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = result.Close() }()

	indexByValue := make(map[string]int, len(rows))
	for i, row := range rows {
		indexByValue[row.Value] = i
		setVisitMetrics(&rows[i], 0, 0, 0)
	}

	for result.Next() {
		var value string
		var visits int64
		var bounces int64
		var averageMs float64
		err := result.Scan(&value, &visits, &bounces, &averageMs)
		if err != nil {
			return err
		}

		index, ok := indexByValue[value]
		if !ok {
			continue
		}

		bounceRate := 0.0
		if visits > 0 {
			bounceRate = float64(bounces) / float64(visits)
		}
		setVisitMetrics(&rows[index], visits, bounceRate, averageMs/1000)
	}
	return result.Err()
}

// visitMetricsColumns returns the column that holds the value, and a condition that keeps the
// rows that carry the value for a visit.
func visitMetricsColumns(dim string) (column string, keep string, err error) {
	switch dim {
	case "path", "hostname":
		return dim, "type = 'pageview'", nil
	case "entry", "exit", "referrer", "utm_source", "utm_medium", "utm_campaign":
		keep = "type = 'pageview' AND ts = " + firstOrLast(dim) + "(CASE WHEN type = 'pageview' THEN ts END) OVER w"
		return visitColumns[dim], keep, nil
	case "country", "browser", "os", "device":
		return dim, "1", nil
	case "event":
		return "name", "type = 'event'", nil
	default:
		return "", "", fmt.Errorf("unknown dimension %q", dim)
	}
}

func setVisitMetrics(row *BreakdownRow, visits int64, bounceRate float64, avgDuration float64) {
	row.Visits = &visits
	row.BounceRate = &bounceRate
	row.AvgDuration = &avgDuration
}
