package api

import (
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

const (
	maxRangeDays  = 5 * 366
	maxHourlyDays = 7
	maxDailyDays  = 400

	// Without an interval in the request, short ranges get hours and ranges up to about a
	// quarter get days. Anything longer gets months.
	hourlyByDefaultUpToDays = 2
	dailyByDefaultUpToDays  = 93
)

// period is a parsed date range in a time zone.
type period struct {
	From     string // YYYY-MM-DD, inclusive
	To       string // YYYY-MM-DD, inclusive
	TZ       string
	Interval string // hour | day | week | month
	loc      *time.Location
	start    time.Time
	end      time.Time // exclusive: midnight after To
}

func (p period) timeRange() store.Range {
	return store.Range{From: p.start, To: p.end}
}

// parsePeriod reads the from, to, tz and interval query parameters.
// Defaults: tz=UTC, from=today, to=from, and an interval chosen from the range length.
func parsePeriod(q url.Values, now time.Time) (period, error) {
	p := period{
		TZ:       q.Get("tz"),
		From:     q.Get("from"),
		To:       q.Get("to"),
		Interval: q.Get("interval"),
	}

	if p.TZ == "" {
		p.TZ = "UTC"
	}
	loc, err := time.LoadLocation(p.TZ)
	if err != nil {
		return p, fmt.Errorf("unknown time zone %q", p.TZ)
	}
	p.loc = loc

	if p.From == "" {
		p.From = now.In(loc).Format(time.DateOnly)
	}
	if p.To == "" {
		p.To = p.From
	}

	from, err := time.ParseInLocation(time.DateOnly, p.From, loc)
	if err != nil {
		return p, errors.New("from must be YYYY-MM-DD")
	}
	to, err := time.ParseInLocation(time.DateOnly, p.To, loc)
	if err != nil {
		return p, errors.New("to must be YYYY-MM-DD")
	}
	if to.Before(from) {
		return p, errors.New("to must not be before from")
	}

	p.start = from
	p.end = time.Date(to.Year(), to.Month(), to.Day()+1, 0, 0, 0, 0, loc)

	days := wholeDays(p.start, p.end)
	if days > maxRangeDays {
		return p, fmt.Errorf("range must be at most %d days", maxRangeDays)
	}

	if p.Interval == "" {
		p.Interval = defaultInterval(days)
		return p, nil
	}
	err = checkInterval(p.Interval, days)
	if err != nil {
		return p, err
	}
	return p, nil
}

func defaultInterval(days int) string {
	if days <= hourlyByDefaultUpToDays {
		return "hour"
	}
	if days <= dailyByDefaultUpToDays {
		return "day"
	}
	return "month"
}

func checkInterval(interval string, days int) error {
	switch interval {
	case "hour":
		if days > maxHourlyDays {
			return fmt.Errorf("hourly interval supports at most %d days", maxHourlyDays)
		}
	case "day":
		if days > maxDailyDays {
			return fmt.Errorf("daily interval supports at most %d days", maxDailyDays)
		}
	case "week", "month":
	default:
		return errors.New("interval must be hour, day, week or month")
	}
	return nil
}

// wholeDays counts the days between two midnights. A day with a DST change is 23 or 25 hours
// long, so the hours are rounded rather than truncated.
func wholeDays(start, end time.Time) int {
	hours := end.Sub(start).Hours()
	return int(hours/24 + 0.5)
}

// bounds returns bucket boundaries from start to end in the period's time zone.
// Daily and monthly buckets follow local midnight, so DST days are 23 or 25 hours.
func (p period) bounds() []time.Time {
	boundaries := []time.Time{p.start}
	current := p.start
	for current.Before(p.end) {
		current = p.nextBoundary(current)
		if current.After(p.end) {
			current = p.end
		}
		boundaries = append(boundaries, current)
	}
	return boundaries
}

func (p period) nextBoundary(t time.Time) time.Time {
	switch p.Interval {
	case "hour":
		return t.Add(time.Hour)
	case "day":
		return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, p.loc)
	case "week":
		// Weeks start on Monday, so the first bucket may be shorter.
		nextMonday := t.Day() + daysUntilNextMonday(t.Weekday())
		return time.Date(t.Year(), t.Month(), nextMonday, 0, 0, 0, 0, p.loc)
	default: // month
		return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, p.loc)
	}
}

// daysUntilNextMonday is 7 on a Monday, 6 on a Tuesday, and so on down to 1 on a Sunday.
func daysUntilNextMonday(day time.Weekday) int {
	if day == time.Sunday {
		return 1
	}
	return 8 - int(day)
}

// mondayFirstIndex numbers the days of the week from Monday (0) to Sunday (6).
func mondayFirstIndex(day time.Weekday) int {
	if day == time.Sunday {
		return 6
	}
	return int(day) - 1
}

// comparison returns the period to compare p with.
//
//   - "year" is the same dates a year earlier.
//   - Otherwise it is the period of the same length just before. Whole calendar months shift by
//     months, so last month compares with the month before it.
func (p period) comparison(mode string) period {
	compared := p

	switch {
	case mode == "year":
		compared.start = p.start.AddDate(-1, 0, 0)
		compared.end = p.end.AddDate(-1, 0, 0)
	case p.start.Day() == 1 && p.end.Day() == 1:
		months := (p.end.Year()-p.start.Year())*12 + int(p.end.Month()-p.start.Month())
		compared.start = p.start.AddDate(0, -months, 0)
		compared.end = p.start
	default:
		days := wholeDays(p.start, p.end)
		compared.start = p.start.AddDate(0, 0, -days)
		compared.end = p.start
	}

	compared.From = compared.start.Format(time.DateOnly)
	compared.To = compared.end.AddDate(0, 0, -1).Format(time.DateOnly)
	return compared
}

// parseCompare reads the compare parameter: "", "previous" or "year".
func parseCompare(q url.Values) (string, error) {
	compare := q.Get("compare")
	switch compare {
	case "", "previous", "year":
		return compare, nil
	default:
		return "", errors.New("compare must be previous or year")
	}
}

type periodJSON struct {
	From     string `json:"from"`
	To       string `json:"to"`
	TZ       string `json:"tz"`
	Interval string `json:"interval"`
}

func (p period) json() periodJSON {
	return periodJSON{From: p.From, To: p.To, TZ: p.TZ, Interval: p.Interval}
}
