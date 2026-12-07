package api

import (
	"net/url"
	"testing"
	"time"
)

var now = time.Date(2026, 11, 3, 15, 0, 0, 0, time.UTC)

func TestParsePeriodDefaults(t *testing.T) {
	p, err := parsePeriod(url.Values{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if p.From != "2026-11-03" || p.To != "2026-11-03" || p.TZ != "UTC" || p.Interval != "hour" {
		t.Fatalf("period = %+v", p)
	}
	if got := len(p.bounds()) - 1; got != 24 {
		t.Fatalf("buckets = %d, want 24", got)
	}
}

func TestParsePeriodAutoInterval(t *testing.T) {
	for _, c := range []struct{ from, to, want string }{
		{"2026-11-01", "2026-11-02", "hour"},
		{"2026-10-01", "2026-10-31", "day"},
		{"2025-11-01", "2026-10-31", "month"},
	} {
		p, err := parsePeriod(url.Values{"from": {c.from}, "to": {c.to}}, now)
		if err != nil || p.Interval != c.want {
			t.Errorf("%s..%s: interval %q, err %v; want %q", c.from, c.to, p.Interval, err, c.want)
		}
	}
}

func TestBoundsFollowDST(t *testing.T) {
	// Europe/Oslo leaves DST on 2026-10-25: that local day has 25 hours.
	p, err := parsePeriod(url.Values{"from": {"2026-10-24"}, "to": {"2026-10-26"}, "tz": {"Europe/Oslo"}, "interval": {"day"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	b := p.bounds()
	if len(b) != 4 {
		t.Fatalf("bounds = %v", b)
	}
	if d := b[2].Sub(b[1]); d != 25*time.Hour {
		t.Fatalf("DST day length = %v, want 25h", d)
	}
	for _, t0 := range b {
		if lt := t0.In(p.loc); lt.Hour() != 0 {
			t.Fatalf("bucket %v does not start at local midnight", lt)
		}
	}

	hourly, _ := parsePeriod(url.Values{"from": {"2026-10-25"}, "tz": {"Europe/Oslo"}}, now)
	if got := len(hourly.bounds()) - 1; got != 25 {
		t.Fatalf("hourly buckets on DST day = %d, want 25", got)
	}
}

func TestBoundsWhereDSTStartsAtMidnight(t *testing.T) {
	// On these dates local time jumps from 00:00 to 01:00, so the day has no midnight.
	for _, c := range []struct{ tz, date string }{
		{"America/Santiago", "2026-09-06"},
		{"America/Havana", "2026-03-08"},
		{"America/Sao_Paulo", "2018-11-04"},
		{"Atlantic/Azores", "2026-03-29"},
		{"Africa/Cairo", "2026-04-24"},
		{"Asia/Beirut", "2026-03-29"},
	} {
		date, err := time.Parse(time.DateOnly, c.date)
		if err != nil {
			t.Fatal(err)
		}
		before := date.AddDate(0, 0, -1).Format(time.DateOnly)
		after := date.AddDate(0, 0, 1).Format(time.DateOnly)

		for _, interval := range []string{"day", "week", "month"} {
			p, err := parsePeriod(url.Values{"from": {before}, "to": {after}, "tz": {c.tz}, "interval": {interval}}, now)
			if err != nil {
				t.Fatal(err)
			}
			bounds := p.bounds()
			for i := 1; i < len(bounds); i++ {
				if !bounds[i].After(bounds[i-1]) {
					t.Errorf("%s by %s: bound %v is not after %v", c.tz, interval, bounds[i], bounds[i-1])
				}
			}
			if got := bounds[len(bounds)-1]; !got.Equal(p.timeRange().To) {
				t.Errorf("%s by %s: last bound = %v, want %v", c.tz, interval, got, p.timeRange().To)
			}
			if interval != "day" {
				continue
			}
			if len(bounds) != 4 {
				t.Fatalf("%s: bounds = %v", c.tz, bounds)
			}
			if got := bounds[1].Format("2006-01-02 15:04"); got != c.date+" 01:00" {
				t.Errorf("%s: the day starts at %s, want 01:00", c.tz, got)
			}
			if got := bounds[2].Sub(bounds[1]); got != 23*time.Hour {
				t.Errorf("%s: day length = %v, want 23h", c.tz, got)
			}
		}

		hourly, err := parsePeriod(url.Values{"from": {c.date}, "tz": {c.tz}}, now)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(hourly.bounds()) - 1; got != 23 {
			t.Errorf("%s: hourly buckets = %d, want 23", c.tz, got)
		}
	}
}

func TestBoundsMonthly(t *testing.T) {
	p, err := parsePeriod(url.Values{"from": {"2026-01-15"}, "to": {"2026-03-10"}, "interval": {"month"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	b := p.bounds()
	want := []string{"2026-01-15", "2026-02-01", "2026-03-01", "2026-03-11"}
	if len(b) != len(want) {
		t.Fatalf("bounds = %v", b)
	}
	for i, w := range want {
		if got := b[i].Format(time.DateOnly); got != w {
			t.Fatalf("bound %d = %s, want %s", i, got, w)
		}
	}
}

func TestParsePeriodErrors(t *testing.T) {
	for name, q := range map[string]url.Values{
		"bad tz":         {"tz": {"Mars/Olympus"}},
		"bad date":       {"from": {"03.11.2026"}},
		"reversed":       {"from": {"2026-11-03"}, "to": {"2026-11-01"}},
		"too long":       {"from": {"2010-01-01"}, "to": {"2026-01-01"}},
		"hourly too far": {"from": {"2026-01-01"}, "to": {"2026-02-01"}, "interval": {"hour"}},
		"bad interval":   {"interval": {"fortnight"}},
		"bad to":         {"from": {"2026-11-01"}, "to": {"03.11.2026"}},
		"daily too far":  {"from": {"2025-01-01"}, "to": {"2026-02-05"}, "interval": {"day"}},
	} {
		if _, err := parsePeriod(q, now); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestBoundsWeekly(t *testing.T) {
	// Wednesday 2026-11-04 to Sunday 2026-11-15: a short first week, then a full one.
	p, err := parsePeriod(url.Values{"from": {"2026-11-04"}, "to": {"2026-11-15"}, "interval": {"week"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	b := p.bounds()
	want := []string{"2026-11-04", "2026-11-09", "2026-11-16"}
	if len(b) != len(want) {
		t.Fatalf("bounds = %v", b)
	}
	for i, w := range want {
		if got := b[i].Format(time.DateOnly); got != w {
			t.Errorf("bound %d = %s, want %s", i, got, w)
		}
	}
}

func TestComparison(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to, mode string
		want           [2]string
	}{
		"7 days":     {"2026-11-01", "2026-11-07", "previous", [2]string{"2026-10-25", "2026-10-31"}},
		"last month": {"2026-10-01", "2026-10-31", "previous", [2]string{"2026-09-01", "2026-09-30"}},
		"12 months":  {"2025-12-01", "2026-11-30", "", [2]string{"2024-12-01", "2025-11-30"}},
		"DST day":    {"2026-09-06", "2026-09-06", "previous", [2]string{"2026-09-05", "2026-09-05"}},
		"year":       {"2026-11-01", "2026-11-07", "year", [2]string{"2025-11-01", "2025-11-07"}},
	} {
		p, err := parsePeriod(url.Values{"from": {tc.from}, "to": {tc.to}, "tz": {"America/Santiago"}}, now)
		if err != nil {
			t.Fatal(err)
		}
		c := p.comparison(tc.mode)
		if got := [2]string{c.From, c.To}; got != tc.want {
			t.Errorf("%s: comparison = %v, want %v", name, got, tc.want)
		}
	}
}

func TestComparedRangeStopsWhereARunningPeriodHasCome(t *testing.T) {
	for name, tc := range map[string]struct {
		from, to, mode, now string
		want                [2]string
	}{
		"today":          {"2026-11-10", "2026-11-10", "previous", "2026-11-10T09:30:00+01:00", [2]string{"2026-11-09 00:00", "2026-11-09 09:30"}},
		"7 days":         {"2026-11-04", "2026-11-10", "previous", "2026-11-10T09:30:00+01:00", [2]string{"2026-10-28 00:00", "2026-11-03 09:30"}},
		"year":           {"2026-11-10", "2026-11-10", "year", "2026-11-10T09:30:00+01:00", [2]string{"2025-11-10 00:00", "2025-11-10 09:30"}},
		"mid-month":      {"2026-11-01", "2026-11-30", "previous", "2026-11-10T09:30:00+01:00", [2]string{"2026-10-01 00:00", "2026-10-10 09:30"}},
		"shorter month":  {"2026-03-01", "2026-03-31", "previous", "2026-03-31T09:30:00+02:00", [2]string{"2026-02-01 00:00", "2026-03-01 00:00"}},
		"clock change":   {"2026-10-25", "2026-10-25", "previous", "2026-10-25T09:30:00+01:00", [2]string{"2026-10-24 00:00", "2026-10-24 09:30"}},
		"finished":       {"2026-11-09", "2026-11-09", "previous", "2026-11-10T09:30:00+01:00", [2]string{"2026-11-08 00:00", "2026-11-09 00:00"}},
		"not yet begun":  {"2026-11-12", "2026-11-12", "previous", "2026-11-10T09:30:00+01:00", [2]string{"2026-11-11 00:00", "2026-11-12 00:00"}},
		"today, in zone": {"2026-11-10", "2026-11-10", "previous", "2026-11-09T23:30:00Z", [2]string{"2026-11-09 00:00", "2026-11-09 00:30"}},
	} {
		at, err := time.Parse(time.RFC3339, tc.now)
		if err != nil {
			t.Fatal(err)
		}
		p, err := parsePeriod(url.Values{"from": {tc.from}, "to": {tc.to}, "tz": {"Europe/Oslo"}}, at)
		if err != nil {
			t.Fatal(err)
		}
		r := p.comparedRange(tc.mode)
		const minutes = "2006-01-02 15:04"
		if got := [2]string{r.From.Format(minutes), r.To.Format(minutes)}; got != tc.want {
			t.Errorf("%s: compared range = %v, want %v", name, got, tc.want)
		}
	}
}

func TestParseFilters(t *testing.T) {
	fs, err := parseFilters(url.Values{"f": {"path:is:/a:b", "country:is_not:NO"}})
	if err != nil || len(fs) != 2 || fs[0].Value != "/a:b" || fs[1].Op != "is_not" {
		t.Fatalf("filters = %+v, %v", fs, err)
	}
	for _, bad := range []string{"path", "path:is", "password:is:x", "path:like:x"} {
		if _, err := parseFilters(url.Values{"f": {bad}}); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestParsePeriodLimitsAreInclusive(t *testing.T) {
	from := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		interval string
		days     int
	}{{"hour", maxHourlyDays}, {"day", maxDailyDays}, {"month", maxRangeDays}} {
		q := func(days int) url.Values {
			return url.Values{"from": {from.Format(time.DateOnly)}, "to": {from.AddDate(0, 0, days-1).Format(time.DateOnly)}, "interval": {c.interval}}
		}
		if _, err := parsePeriod(q(c.days), now); err != nil {
			t.Errorf("%s over %d days: %v", c.interval, c.days, err)
		}
		if _, err := parsePeriod(q(c.days+1), now); err == nil {
			t.Errorf("%s over %d days: expected error", c.interval, c.days+1)
		}
	}
}
