package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/text"
)

// Errors returned by the goal methods.
var (
	ErrGoalExists  = errors.New("this goal already exists")
	ErrGoalInvalid = errors.New("a goal is an event name, or a path starting with /")
	ErrGoalLimit   = fmt.Errorf("a site can have at most %d goals", MaxGoals)
)

// Limits on goals. Every goal adds two aggregates to the GoalStats query.
const (
	MaxGoals        = 50
	maxGoalEventLen = 64   // as ingest truncates event names
	maxGoalPathLen  = 1024 // as ingest truncates paths
)

const (
	goalKindEvent    = "event"
	goalKindPath     = "path"
	goalPathWildcard = "*"

	// GoalStats scans the visitors, then a visitor count and a completion count per goal.
	columnsPerGoal = 2
)

// Goal is what counts as a conversion: a custom event by name, or a page view whose path
// matches Value, where * matches any run of characters (including /).
type Goal struct {
	ID        int64
	SiteID    string
	Kind      string // "event" or "path"
	Value     string
	CreatedAt time.Time
}

// normalizeGoal cleans and cuts the value the way ingest does with what it stores, so a
// goal typed as sent matches the stored events, and checks it against the kind.
func normalizeGoal(kind, value string) (string, error) {
	value = strings.TrimSpace(text.Clean(value))
	switch kind {
	case goalKindEvent:
		value = text.Truncate(value, maxGoalEventLen)
		if value == "" {
			return "", ErrGoalInvalid
		}
	case goalKindPath:
		// Paths may contain # (hash-router routes) and ? (decoded from %3F) like stored ones.
		value = text.Truncate(value, maxGoalPathLen)
		if !strings.HasPrefix(value, "/") {
			return "", ErrGoalInvalid
		}
	default:
		return "", ErrGoalInvalid
	}
	return value, nil
}

// ListGoals returns a site's goals, oldest first.
func (s *Store) ListGoals(ctx context.Context, siteID string) ([]Goal, error) {
	rows, err := s.rdb.QueryContext(ctx,
		`SELECT id, site_id, kind, value, created_at FROM goals WHERE site_id = ? ORDER BY id`, siteID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	goals := []Goal{}
	for rows.Next() {
		var goal Goal
		var created int64
		err := rows.Scan(&goal.ID, &goal.SiteID, &goal.Kind, &goal.Value, &created)
		if err != nil {
			return nil, err
		}
		goal.CreatedAt = time.UnixMilli(created).UTC()
		goals = append(goals, goal)
	}
	return goals, rows.Err()
}

// CreateGoal adds a goal to a site. It returns ErrGoalInvalid for a bad kind or value,
// ErrGoalExists for a duplicate and ErrGoalLimit when the site has MaxGoals already.
func (s *Store) CreateGoal(ctx context.Context, siteID, kind, value string) (Goal, error) {
	value, err := normalizeGoal(kind, value)
	if err != nil {
		return Goal{}, err
	}
	goal := Goal{
		SiteID:    siteID,
		Kind:      kind,
		Value:     value,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}

	// The limit check and the insert are one statement, so concurrent requests cannot
	// overshoot it.
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO goals (site_id, kind, value, created_at)
		 SELECT ?1, ?2, ?3, ?4 WHERE (SELECT COUNT(*) FROM goals WHERE site_id = ?1) < ?5`,
		siteID, kind, value, goal.CreatedAt.UnixMilli(), MaxGoals)
	if isUniqueViolation(err) {
		return Goal{}, ErrGoalExists
	}
	if err != nil {
		return Goal{}, err
	}

	inserted, err := res.RowsAffected()
	if err != nil {
		return Goal{}, err
	}
	if inserted == 0 {
		return Goal{}, ErrGoalLimit
	}

	goal.ID, err = res.LastInsertId()
	if err != nil {
		return Goal{}, err
	}
	return goal, nil
}

// DeleteGoal removes one of a site's goals; ErrNotFound if the site has no such goal.
func (s *Store) DeleteGoal(ctx context.Context, siteID string, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM goals WHERE site_id = ? AND id = ?`, siteID, id)
	if err != nil {
		return err
	}
	deleted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// GoalResult is how often one goal was reached.
type GoalResult struct {
	Goal        Goal
	Visitors    int64 // distinct visitors who reached the goal
	Completions int64 // matching events or page views
}

// GoalStats is the conversion data for a range: Visitors, the same number Summary reports,
// is the denominator for each goal's conversion rate.
type GoalStats struct {
	Visitors int64
	Goals    []GoalResult
}

// globPattern turns a goal path into a GLOB pattern in which only * is special.
func globPattern(path string) string {
	return strings.NewReplacer("[", "[[]", "?", "[?]").Replace(path)
}

// goalCond returns a condition matching the rows that reach goal, and its argument. The SQL
// itself comes only from constants.
func goalCond(goal Goal) (string, any) {
	if goal.Kind == goalKindEvent {
		return `(type = 'event' AND name = ?)`, goal.Value
	}
	if strings.Contains(goal.Value, goalPathWildcard) {
		return `(type = 'pageview' AND path GLOB ?)`, globPattern(goal.Value)
	}
	return `(type = 'pageview' AND path = ?)`, goal.Value
}

// GoalStats counts, for each goal, the visitors who reached it and how often, in one pass
// over the range. Filters select whole visits, as for the event breakdown: with a path
// filter, a conversion counts when it happened in a visit that viewed the page.
func (s *Store) GoalStats(ctx context.Context, siteID string, r Range, f Filters, goals []Goal) (GoalStats, error) {
	stats := GoalStats{Goals: make([]GoalResult, len(goals))}
	columns := make([]any, 0, 1+columnsPerGoal*len(goals))
	columns = append(columns, &stats.Visitors)
	for i, goal := range goals {
		result := &stats.Goals[i]
		result.Goal = goal
		columns = append(columns, &result.Visitors, &result.Completions)
	}

	query, args := goalStatsSQL(siteID, r, f, goals)
	err := s.rdb.QueryRowContext(ctx, query, args...).Scan(columns...)
	return stats, err
}

// goalStatsSQL selects the visitors as Summary counts them, then two aggregates per goal.
func goalStatsSQL(siteID string, r Range, f Filters, goals []Goal) (string, []any) {
	scope := eventScope{siteID: siteID, period: r, filters: f}
	visitorWhere, args := scope.where(eachPageView)
	// Without INDEXED BY the planner walks the covering events_site_visitor index over the
	// site's whole history instead of seeking the range.
	visitorsColumn := "(SELECT COUNT(DISTINCT visitor_id) FROM events INDEXED BY events_site_ts WHERE " + visitorWhere + ")"
	// Without goals there is no aggregate, so a FROM clause would yield a row per event, or none.
	if len(goals) == 0 {
		return `SELECT ` + visitorsColumn, args
	}

	columns := make([]string, 0, 1+columnsPerGoal*len(goals))
	columns = append(columns, visitorsColumn)
	for _, goal := range goals {
		condition, arg := goalCond(goal)
		columns = append(columns,
			"COUNT(DISTINCT CASE WHEN "+condition+" THEN visitor_id END)",
			"COALESCE(SUM("+condition+"), 0)")
		args = append(args, arg, arg)
	}

	where, whereArgs := scope.where(wholeVisits)
	args = append(args, whereArgs...)
	// #nosec G202 -- columns and where are built from constants; values are placeholders.
	return `SELECT ` + strings.Join(columns, ", ") + ` FROM events WHERE ` + where, args
}
