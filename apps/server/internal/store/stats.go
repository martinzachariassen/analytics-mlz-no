package store

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

// Range is a half-open time interval [From, To).
type Range struct {
	From, To time.Time
}

// Summary holds aggregate metrics for a range.
type Summary struct {
	Pageviews   int64   `json:"pageviews"`
	Visitors    int64   `json:"visitors"`
	Visits      int64   `json:"visits"`
	BounceRate  float64 `json:"bounce_rate"`  // 0..1, share of visits with at most one page view
	AvgDuration float64 `json:"avg_duration"` // seconds per visit
}

// visitsSQL aggregates visits: one row per session with its page view count
// and duration in milliseconds.
func visitsSQL(where string) string {
	return `SELECT session_id, MIN(ts) AS start, SUM(type = 'pageview') AS pv, MAX(ts) - MIN(ts) AS dur
		FROM events WHERE ` + where + ` GROUP BY session_id`
}

// Summary computes aggregate metrics for a site, narrowed by filters.
func (s *Store) Summary(ctx context.Context, siteID string, r Range, f Filters) (Summary, error) {
	var summary Summary
	scope := eventScope{siteID: siteID, period: r, filters: f}

	where, args := scope.where(eachPageView)
	err := s.rdb.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(type = 'pageview'), 0), COUNT(DISTINCT visitor_id)
		 FROM events WHERE `+where, args...).Scan(&summary.Pageviews, &summary.Visitors)
	if err != nil {
		return summary, err
	}

	var bounces int64
	var averageMs float64
	where, args = scope.where(wholeVisits)
	err = s.rdb.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(pv <= 1), 0), COALESCE(AVG(dur), 0) FROM (`+visitsSQL(where)+`)`,
		args...).Scan(&summary.Visits, &bounces, &averageMs)
	if err != nil {
		return summary, err
	}

	if summary.Visits > 0 {
		summary.BounceRate = float64(bounces) / float64(summary.Visits)
	}
	summary.AvgDuration = averageMs / 1000
	return summary, nil
}

// Bucket is one point in a time series. Visits are counted in the bucket in
// which they started.
type Bucket struct {
	Start       time.Time `json:"t"`
	Pageviews   int64     `json:"pageviews"`
	Visitors    int64     `json:"visitors"`
	Visits      int64     `json:"visits"`
	BounceRate  float64   `json:"bounce_rate"`
	AvgDuration float64   `json:"avg_duration"`
}

// Timeseries returns one bucket per consecutive pair in bounds (len(bounds)-1 buckets).
// Bucket boundaries are computed by the caller so they can follow a time zone, including DST.
func (s *Store) Timeseries(ctx context.Context, siteID string, bounds []time.Time, f Filters) ([]Bucket, error) {
	if len(bounds) < 2 {
		return nil, nil
	}

	bucketCount := len(bounds) - 1
	buckets := make([]Bucket, bucketCount)
	for i := range buckets {
		buckets[i].Start = bounds[i]
	}

	scope := eventScope{
		siteID:  siteID,
		period:  Range{From: bounds[0], To: bounds[bucketCount]},
		filters: f,
	}

	err := s.countPageviewsPerBucket(ctx, scope, bounds, buckets)
	if err != nil {
		return nil, err
	}
	err = s.countVisitsPerBucket(ctx, scope, bounds, buckets)
	if err != nil {
		return nil, err
	}
	return buckets, nil
}

// countPageviewsPerBucket fills in page views and visitors, with one index range scan per bucket.
func (s *Store) countPageviewsPerBucket(ctx context.Context, scope eventScope, bounds []time.Time, buckets []Bucket) error {
	bucketRows := make([]string, len(buckets))
	args := make([]any, 0, len(buckets)*3)
	for i := range buckets {
		bucketRows[i] = "(?, ?, ?)"
		args = append(args, i, bounds[i].UnixMilli(), bounds[i+1].UnixMilli())
	}

	where, whereArgs := scope.whereOn("ev", eachPageView)
	args = append(args, whereArgs...)

	// #nosec G202 -- only "(?, ?, ?)" placeholders are concatenated.
	rows, err := s.rdb.QueryContext(ctx,
		`WITH b(i, s, e) AS (VALUES `+strings.Join(bucketRows, ", ")+`)
		SELECT b.i, COALESCE(SUM(ev.type = 'pageview'), 0), COUNT(DISTINCT ev.visitor_id)
		FROM b LEFT JOIN events ev ON ev.ts >= b.s AND ev.ts < b.e AND `+where+`
		GROUP BY b.i ORDER BY b.i`,
		args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var index int
		var pageviews int64
		var visitors int64
		err := rows.Scan(&index, &pageviews, &visitors)
		if err != nil {
			return err
		}
		buckets[index].Pageviews = pageviews
		buckets[index].Visitors = visitors
	}
	return rows.Err()
}

// countVisitsPerBucket reads one row per visit and counts it in the bucket in which it started.
func (s *Store) countVisitsPerBucket(ctx context.Context, scope eventScope, bounds []time.Time, buckets []Bucket) error {
	where, args := scope.where(wholeVisits)

	// #nosec G202 -- where is built from whitelisted columns; values are placeholders.
	rows, err := s.rdb.QueryContext(ctx, `SELECT start, pv, dur FROM (`+visitsSQL(where)+`)`, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	bucketCount := len(buckets)
	bounces := make([]int64, bucketCount)
	durationMs := make([]float64, bucketCount)

	for rows.Next() {
		var start int64
		var pageviews int64
		var duration int64
		err := rows.Scan(&start, &pageviews, &duration)
		if err != nil {
			return err
		}

		index := sort.Search(bucketCount, func(i int) bool {
			return bounds[i+1].UnixMilli() > start
		})
		if index == bucketCount {
			continue
		}

		buckets[index].Visits++
		durationMs[index] += float64(duration)
		if pageviews <= 1 {
			bounces[index]++
		}
	}
	err = rows.Err()
	if err != nil {
		return err
	}

	for i := range buckets {
		visits := buckets[i].Visits
		if visits == 0 {
			continue
		}
		buckets[i].BounceRate = float64(bounces[i]) / float64(visits)
		buckets[i].AvgDuration = durationMs[i] / float64(visits) / 1000
	}
	return nil
}

// Count is visitors and page views in one step of a histogram.
type Count struct {
	Start     time.Time
	Visitors  int64
	Pageviews int64
}

// Histogram counts visitors and page views in fixed steps (for example a
// minute or an hour) from r.From. Steps without traffic are omitted.
// Visitors are distinct per step.
func (s *Store) Histogram(ctx context.Context, siteID string, r Range, f Filters, step time.Duration) ([]Count, error) {
	stepMs := step.Milliseconds()
	if stepMs <= 0 {
		return nil, errors.New("step must be positive")
	}

	scope := eventScope{siteID: siteID, period: r, filters: f}
	where, whereArgs := scope.where(eachPageView)
	fromMs := r.From.UnixMilli()
	args := append([]any{fromMs, stepMs}, whereArgs...)

	// #nosec G202 -- where is built from whitelisted columns; values are placeholders.
	rows, err := s.rdb.QueryContext(ctx,
		`SELECT (ts - ?) / ?, COUNT(DISTINCT visitor_id), COALESCE(SUM(type = 'pageview'), 0)
		 FROM events WHERE `+where+` GROUP BY 1 ORDER BY 1`,
		args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var counts []Count
	for rows.Next() {
		var stepIndex int64
		var count Count
		err := rows.Scan(&stepIndex, &count.Visitors, &count.Pageviews)
		if err != nil {
			return nil, err
		}
		count.Start = time.UnixMilli(fromMs + stepIndex*stepMs)
		counts = append(counts, count)
	}
	return counts, rows.Err()
}

// CurrentVisitors counts distinct visitors with activity from since up to and including until.
func (s *Store) CurrentVisitors(ctx context.Context, siteID string, since, until time.Time) (int64, error) {
	var visitors int64
	err := s.rdb.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT visitor_id) FROM events WHERE site_id = ? AND ts >= ? AND ts <= ?`,
		siteID, since.UnixMilli(), until.UnixMilli()).Scan(&visitors)
	return visitors, err
}
