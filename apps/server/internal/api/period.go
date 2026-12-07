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
	now      time.Time
	// Calendar dates are kept as UTC midnights: in UTC every day has a midnight and 24 hours.
	firstDay time.Time
	endDay   time.Time // exclusive: the day after To
}

func (p period) timeRange() store.Range {
	return store.Range{
		From: startOfDay(p.firstDay, p.loc),
		To:   startOfDay(p.endDay, p.loc),
	}
}

// parsePeriod reads the from, to, tz and interval query parameters.
// Defaults: tz=UTC, from=today, to=from, and an interval chosen from the range length.
func parsePeriod(q url.Values, now time.Time) (period, error) {
	p := period{
		TZ:       q.Get("tz"),
		From:     q.Get("from"),
		To:       q.Get("to"),
		Interval: q.Get("interval"),
		now:      now,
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

	from, err := time.Parse(time.DateOnly, p.From)
	if err != nil {
		return p, errors.New("from must be YYYY-MM-DD")
	}
	to, err := time.Parse(time.DateOnly, p.To)
	if err != nil {
		return p, errors.New("to must be YYYY-MM-DD")
	}
	if to.Before(from) {
		return p, errors.New("to must not be before from")
	}

	p.firstDay = from
	p.endDay = to.AddDate(0, 0, 1)

	days := wholeDays(p.firstDay, p.endDay)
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

// wholeDays counts the days between two calendar dates.
func wholeDays(first, end time.Time) int {
	return int(end.Sub(first) / (24 * time.Hour))
}

// startOfDay returns the moment a calendar date begins in loc.
func startOfDay(day time.Time, loc *time.Location) time.Time {
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	if midnight.Day() == day.Day() {
		return midnight
	}

	// Where DST starts at midnight, that day has no 00:00 and time.Date can answer 23:00 the
	// evening before. The day begins when the clocks change.
	_, clockChange := midnight.ZoneBounds()
	return clockChange
}

// bounds returns bucket boundaries from start to end in the period's time zone.
// Daily and monthly buckets follow local days, so DST days are 23 or 25 hours.
func (p period) bounds() []time.Time {
	if p.Interval == "hour" {
		return p.hourlyBounds()
	}

	boundaries := []time.Time{startOfDay(p.firstDay, p.loc)}
	day := p.firstDay
	for day.Before(p.endDay) {
		day = p.nextBoundaryDay(day)
		if day.After(p.endDay) {
			day = p.endDay
		}
		boundaries = append(boundaries, startOfDay(day, p.loc))
	}
	return boundaries
}

func (p period) hourlyBounds() []time.Time {
	hours := p.timeRange()
	boundaries := []time.Time{hours.From}
	current := hours.From
	for current.Before(hours.To) {
		current = current.Add(time.Hour)
		if current.After(hours.To) {
			current = hours.To
		}
		boundaries = append(boundaries, current)
	}
	return boundaries
}

func (p period) nextBoundaryDay(day time.Time) time.Time {
	switch p.Interval {
	case "day":
		return day.AddDate(0, 0, 1)
	case "week":
		// Weeks start on Monday, so the first bucket may be shorter.
		return day.AddDate(0, 0, daysUntilNextMonday(day.Weekday()))
	default: // month
		return time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC)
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
		compared.firstDay = p.firstDay.AddDate(-1, 0, 0)
		compared.endDay = p.endDay.AddDate(-1, 0, 0)
	case p.firstDay.Day() == 1 && p.endDay.Day() == 1:
		months := (p.endDay.Year()-p.firstDay.Year())*12 + int(p.endDay.Month()-p.firstDay.Month())
		compared.firstDay = p.firstDay.AddDate(0, -months, 0)
		compared.endDay = p.firstDay
	default:
		days := wholeDays(p.firstDay, p.endDay)
		compared.firstDay = p.firstDay.AddDate(0, 0, -days)
		compared.endDay = p.firstDay
	}

	compared.From = compared.firstDay.Format(time.DateOnly)
	compared.To = compared.endDay.AddDate(0, 0, -1).Format(time.DateOnly)
	return compared
}

// comparedRange is the time range whose totals p is compared with. While p is still running it
// stops as far into the comparison period as now is into p, so today so far is compared with
// yesterday up to the same time of day.
func (p period) comparedRange(mode string) store.Range {
	compared := p.comparison(mode)
	whole := compared.timeRange()
	current := p.timeRange()
	if p.now.Before(current.From) || !p.now.Before(current.To) {
		return whole
	}

	local := p.now.In(p.loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	matchingDay := compared.firstDay.AddDate(0, 0, wholeDays(p.firstDay, today))
	if mode == "year" {
		matchingDay = today.AddDate(-1, 0, 0)
	}
	matchingTime := time.Date(matchingDay.Year(), matchingDay.Month(), matchingDay.Day(),
		local.Hour(), local.Minute(), local.Second(), 0, p.loc)

	// A shorter month ends before its matching day.
	if matchingTime.After(whole.To) {
		return whole
	}
	return store.Range{From: whole.From, To: matchingTime}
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
