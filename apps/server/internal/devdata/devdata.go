// Package devdata generates realistic-looking synthetic traffic for local development,
// so the dashboard can be explored without a real site sending events.
package devdata

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

// Options controls how much traffic Seed generates.
type Options struct {
	Days        int      // days of history ending at Now (two years by default, so "Last 12 months" has a comparison)
	DailyVisits int      // average visits per weekday at the end of the period
	Hostname    string   // hostname recorded on events (the site's domain)
	Profile     *Profile // kind of site; nil uses Blog
	Now         time.Time
	// End stops Seed's traffic at this time instead of Now, for a site that has gone quiet.
	End time.Time
	// Ahead adds this many days of traffic after Now. The public demo's database is written
	// once and read for a year, and a query never counts an event that has not happened yet.
	Ahead    int
	Rand     *rand.Rand     // nil uses a fixed seed, so runs are reproducible
	Location *time.Location // time zone for the daily pattern; nil uses time.Local
	// Spam adds a burst of probing requests from one visitor three days ago, to try
	// `analytics events purge` on.
	Spam bool
}

// Profile describes the kind of site being simulated: its pages and where visitors come from.
type Profile struct {
	entryPages []weighted[string]
	nextPages  []weighted[string]
	sources    []weighted[source]
	// Subdomains some visits arrive on, prepended to Options.Hostname ("" is the domain itself).
	hostPrefixes []weighted[string]
	// Referrer of the big traffic spike in the last month.
	spikeRef string
	// newsletter is where the extra visits come from on newsletterDay, when it goes out each
	// week. The zero source sends none.
	newsletter    source
	newsletterDay time.Weekday
	// saleFrom and saleTo are the days of the month with a sale, when visitors buy more. Zero
	// means no sale.
	saleFrom, saleTo int
}

// longTail returns n paths built by name(i), weighted 1/(i+1) and scaled to sum to total,
// so a few are popular and most are seen now and then.
func longTail(n int, total float64, name func(i int) string) []weighted[string] {
	var harmonicSum float64
	for i := range n {
		harmonicSum += 1 / float64(i+1)
	}
	out := make([]weighted[string], n)
	for i := range n {
		out[i] = weighted[string]{name(i), total / harmonicSum / float64(i+1)}
	}
	return out
}

// smallReferrerWeight is the weight of the most popular small referrer; the rest get a half,
// a third or a quarter of it.
const smallReferrerWeight = 0.6

// smallReferrerSources turns referrer hostnames into sources with small, varying weights.
func smallReferrerSources(hosts []string) []weighted[source] {
	out := make([]weighted[source], len(hosts))
	for i, host := range hosts {
		out[i] = weighted[source]{source{ref: host}, smallReferrerWeight / float64(1+i%4)}
	}
	return out
}

var (
	blogTopics = []string{
		"sqlite", "go", "litestream", "cloud-run", "privacy", "terraform", "react", "vite", "tailwind",
		"postgres", "docker", "github-actions", "observability", "caching", "testing", "http",
	}
	// Enough posts that the pages report needs more than one page of 100 rows.
	blogPosts = longTail(140, 20, func(i int) string {
		return fmt.Sprintf("/blog/notes-on-%s-%d", blogTopics[i%len(blogTopics)], i/len(blogTopics)+1)
	})
	docsSections = []string{"guides", "reference", "integrations", "self-hosting", "api", "cli"}
	docsPages    = []string{
		"install", "configure", "upgrade", "troubleshooting", "overview", "examples", "faq", "limits",
		"security", "migrate",
	}
	docsTail = longTail(len(docsSections)*len(docsPages), 25, func(i int) string {
		return "/docs/" + docsSections[i%len(docsSections)] + "/" + docsPages[i/len(docsSections)]
	})
	// A long tail of small referrers, so the sources report has more than the top ten.
	smallReferrers = smallReferrerSources([]string{
		"lobste.rs", "dev.to", "hashnode.com", "medium.com", "substack.com", "mastodon.social", "fosstodon.org",
		"hachyderm.io", "bsky.app", "threads.net", "facebook.com", "instagram.com", "youtube.com", "slack.com",
		"discord.com", "teams.microsoft.com", "notion.so", "feedly.com", "inoreader.com", "newsblur.com",
		"kagi.com", "ecosia.org", "search.brave.com", "startpage.com", "yandex.ru", "baidu.com", "naver.com",
		"qwant.com", "perplexity.ai", "chatgpt.com", "claude.ai", "gemini.google.com", "golangweekly.com",
		"changelog.com", "tldr.tech", "hn.algolia.com", "tildes.net", "kode24.no", "digi.no", "vg.no",
	})
)

// weighted is one choice for pick: value is chosen with a probability proportional to weight.
type weighted[T any] struct {
	value  T
	weight float64
}

// pick draws one value from items, each with a probability proportional to its weight.
func pick[T any](r *rand.Rand, items []weighted[T]) T {
	var total float64
	for _, item := range items {
		total += item.weight
	}
	remaining := r.Float64() * total
	for _, item := range items {
		remaining -= item.weight
		if remaining < 0 {
			return item.value
		}
	}
	return items[len(items)-1].value
}

// Blog is a personal blog: mostly search and social traffic.
var Blog = &Profile{
	entryPages: append([]weighted[string]{
		{"/", 40}, {"/blog/sqlite-on-cloud-run", 18}, {"/blog/privacy-first-analytics", 14},
		{"/blog", 8}, {"/projects", 8}, {"/blog/go-1-27-notes", 7}, {"/about", 5}, {"/pricing", 3},
		{"/blog/ærlig-talt-om-sqlite", 2},
		{"/blog/2026/11/running-sqlite-on-serverless-containers-without-losing-a-single-write", 1},
	}, blogPosts...),
	nextPages: append([]weighted[string]{
		{"/blog", 25}, {"/projects", 15}, {"/about", 15}, {"/", 10}, {"/contact", 8}, {"/pricing", 6},
		{"/blog/sqlite-on-cloud-run", 10}, {"/blog/privacy-first-analytics", 9}, {"/blog/go-1-27-notes", 8},
	}, blogPosts...),
	sources: append([]weighted[source]{
		{source{}, 30}, // direct
		{source{ref: "google.com"}, 28},
		{source{ref: "duckduckgo.com"}, 5},
		{source{ref: "bing.com"}, 3},
		{source{ref: "news.ycombinator.com"}, 4},
		{source{ref: "github.com"}, 7},
		{source{ref: "linkedin.com"}, 5},
		{source{ref: "t.co"}, 3},
		{source{ref: "reddit.com"}, 4},
		{source{utmSource: "newsletter", utmMedium: "email", utmCampaign: "monthly"}, 4},
		{source{ref: "linkedin.com", utmSource: "linkedin", utmMedium: "social", utmCampaign: "launch"}, 2},
		{source{utmSource: "newsletter", utmMedium: "email", utmCampaign: "autumn-launch"}, 1.5},
		{source{ref: "mastodon.social", utmSource: "mastodon", utmMedium: "social", utmCampaign: "autumn-launch"}, 1},
		{source{utmSource: "podcast"}, 0.5}, // a source without medium or campaign
	}, smallReferrers...),
	hostPrefixes: []weighted[string]{{"", 90}, {"www.", 8}, {"staging.", 2}},
	spikeRef:     "news.ycombinator.com",
}

// Docs is a documentation site: developers arriving from GitHub and search.
var Docs = &Profile{
	entryPages: append([]weighted[string]{
		{"/", 20}, {"/docs/getting-started", 30}, {"/docs/tracking-script", 18},
		{"/docs/self-hosting", 14}, {"/docs/api", 12}, {"/changelog", 6},
	}, docsTail...),
	nextPages: append([]weighted[string]{
		{"/docs/getting-started", 15}, {"/docs/tracking-script", 20}, {"/docs/custom-events", 15},
		{"/docs/self-hosting", 15}, {"/docs/api", 15}, {"/docs/faq", 10}, {"/changelog", 5},
	}, docsTail...),
	sources: []weighted[source]{
		{source{}, 25},
		{source{ref: "github.com"}, 30},
		{source{ref: "google.com"}, 25},
		{source{ref: "duckduckgo.com"}, 6},
		{source{ref: "stackoverflow.com"}, 6},
		{source{ref: "pkg.go.dev"}, 4},
		{source{ref: "reddit.com"}, 4},
		{source{ref: "github.com", utmSource: "github", utmMedium: "referral", utmCampaign: "readme"}, 3},
		{source{utmSource: "newsletter", utmMedium: "email", utmCampaign: "docs-update"}, 1.5},
	},
	spikeRef: "reddit.com",
}

// Portfolio is a small personal portfolio.
var Portfolio = &Profile{
	entryPages: []weighted[string]{
		{"/", 60}, {"/work", 15}, {"/work/fjord-labs", 10}, {"/cv", 10}, {"/contact", 5},
	},
	nextPages: []weighted[string]{
		{"/work", 30}, {"/work/fjord-labs", 20}, {"/work/mlz", 15}, {"/cv", 20}, {"/contact", 15},
	},
	sources: []weighted[source]{
		{source{}, 40},
		{source{ref: "google.com"}, 25},
		{source{ref: "linkedin.com"}, 25},
		{source{ref: "github.com"}, 10},
	},
	spikeRef: "linkedin.com",
}

// Shop is a small online coffee shop: product pages, a cart and a checkout, so goals and
// conversion rates have something to show.
var Shop = &Profile{
	entryPages: append([]weighted[string]{
		{"/", 35}, {"/products", 15}, {"/products/fjellbris-espresso", 12}, {"/products/morgengry-filter", 10},
		{"/subscriptions", 8}, {"/brew-guides/aeropress", 8}, {"/brew-guides/v60", 6}, {"/visit-us", 5},
		{"/products/v60-dripper", 5}, {"/products/nordlys-decaf", 4}, {"/products/gift-card", 3},
	}, shopProducts...),
	nextPages: append([]weighted[string]{
		{"/products", 25}, {"/cart", 18}, {"/checkout", 9}, {"/products/fjellbris-espresso", 10},
		{"/products/morgengry-filter", 8}, {"/subscriptions", 6}, {"/visit-us", 4}, {"/", 6},
	}, shopProducts...),
	sources: []weighted[source]{
		{source{}, 30},
		{source{ref: "google.com"}, 30},
		{source{ref: "instagram.com"}, 10},
		{source{ref: "facebook.com"}, 5},
		{source{ref: "pinterest.com"}, 3},
		{source{ref: "duckduckgo.com"}, 3},
		{source{ref: "bing.com"}, 2},
		{source{ref: "tripadvisor.com"}, 1},
		{source{utmSource: "newsletter", utmMedium: "email", utmCampaign: "weekly-roast"}, 5},
		{source{ref: "google.com", utmSource: "google", utmMedium: "cpc", utmCampaign: "brand"}, 4},
		{source{ref: "instagram.com", utmSource: "instagram", utmMedium: "social", utmCampaign: "winter-blend"}, 3},
	},
	hostPrefixes:  []weighted[string]{{"", 95}, {"www.", 5}},
	spikeRef:      "instagram.com",
	newsletter:    source{utmSource: "newsletter", utmMedium: "email", utmCampaign: "weekly-roast"},
	newsletterDay: time.Thursday,
	// Payday in Norway is the 20th.
	saleFrom: 20,
	saleTo:   24,
}

var (
	shopOrigins = []string{"ethiopia", "kenya", "colombia", "brazil", "guatemala", "rwanda", "peru", "honduras"}
	// Seasonal single origins: a long tail behind the house blends.
	shopProducts = longTail(24, 12, func(i int) string {
		return fmt.Sprintf("/products/%s-lot-%d", shopOrigins[i%len(shopOrigins)], i/len(shopOrigins)+1)
	})
)

var (
	countries = []weighted[string]{
		{"NO", 42}, {"SE", 10}, {"DK", 6}, {"DE", 8}, {"GB", 7}, {"US", 14}, {"NL", 4}, {"FI", 3}, {"FR", 3}, {"PL", 3},
		{"ES", 1.5}, {"IT", 1.5}, {"CA", 2}, {"BR", 1.5}, {"MX", 0.6}, {"AR", 0.4}, {"IN", 2}, {"JP", 1.2},
		{"KR", 0.6}, {"SG", 0.5}, {"AU", 1.2}, {"NZ", 0.3}, {"ZA", 0.4}, {"NG", 0.3}, {"KE", 0.2}, {"EG", 0.2},
		{"", 2.2}, // not found in the GeoIP database
	}

	clients = []weighted[client]{
		{client{"Chrome", "macOS", "desktop"}, 22},
		{client{"Safari", "macOS", "desktop"}, 10},
		{client{"Firefox", "macOS", "desktop"}, 4},
		{client{"Chrome", "Windows", "desktop"}, 16},
		{client{"Edge", "Windows", "desktop"}, 7},
		{client{"Firefox", "Windows", "desktop"}, 4},
		{client{"Firefox", "Linux", "desktop"}, 4},
		{client{"Chrome", "Linux", "desktop"}, 3},
		{client{"Safari", "iOS", "mobile"}, 16},
		{client{"Chrome", "Android", "mobile"}, 10},
		{client{"Safari", "iOS", "tablet"}, 3},
		{client{"Samsung Browser", "Android", "mobile"}, 1},
		{client{"Chrome", "Android", "tablet"}, 1},
		{client{"Chrome", "ChromeOS", "desktop"}, 1},
		{client{"Opera", "Windows", "desktop"}, 0.7},
		{client{"Vivaldi", "Linux", "desktop"}, 0.3},
		{client{"Chrome", "Linux", "other"}, 0.5}, // a TV or a console
		{client{"", "", "other"}, 1},              // a user agent the parser does not know
	}

	searchQueries = []string{
		"install", "docker", "goals", "csv export", "retention", "litestream", "backup", "restore",
		"api key", "oauth", "github login", "custom events", "spa", "hash routing", "utm", "bots", "rate limit",
		"proxy", "nginx", "caddy", "cloud run", "terraform", "self-hosting", "upgrade", "purge", "timezone",
		"country", "privacy", "gdpr",
	}

	// Relative traffic per hour of day (local time).
	hourly = []float64{
		1, 0.6, 0.4, 0.3, 0.3, 0.5, 1.2, 2.5, 4, 5, 5.5, 5.5,
		5.2, 5.2, 5, 4.8, 4.5, 4.2, 4.5, 5, 4.8, 4, 3, 1.8,
	}
	hourTotal = sum(hourly)

	outboundURLs = []weighted[string]{
		{"https://github.com/martinzachariassen", 5},
		{"https://www.linkedin.com/", 2},
		{"https://litestream.io/", 3},
		{"https://cloud.google.com/run", 2},
	}

	contactTopics       = []weighted[string]{{"work", 3}, {"question", 2}, {"other", 1}}
	newsletterPositions = []weighted[string]{{"footer", 3}, {"hero", 2}, {"sidebar", 1}, {"popup", 0.5}}
	plans               = []weighted[string]{{"hobby", 5}, {"pro", 3}, {"team", 1}}
	seatCounts          = []weighted[string]{{"1", 5}, {"3", 2}, {"10", 1}}
	codeLanguages       = []weighted[string]{{"go", 4}, {"sql", 2}, {"sh", 2}, {"hcl", 1}}
	paymentMethods      = []weighted[string]{{"card", 6}, {"mobile", 4}, {"invoice", 1}}
	subscriptionPlans   = []weighted[string]{{"fortnightly", 3}, {"monthly", 2}, {"weekly", 1}}
)

type source struct{ ref, utmSource, utmMedium, utmCampaign string }

type client struct{ browser, os, device string }

// visitor is someone who may come back later the same day (visitor ids rotate daily).
type visitor struct {
	id      int64
	country string
	client  client
}

func sum(values []float64) float64 {
	var total float64
	for _, value := range values {
		total += value
	}
	return total
}

const (
	defaultDays        = 730
	defaultDailyVisits = 80

	// returnRate is the share of visits made by someone who already visited that day.
	returnRate = 0.25
	// visitJitter is the standard deviation of a day's visits, as a share of the expected number.
	visitJitter = 0.15

	// bigSpikeDaysAgo puts the big spike (a post on Hacker News, say) three weeks back, so it
	// shows in "Last 30 days" without skewing "Last 7 days" against the week before.
	bigSpikeDaysAgo  = 20
	bigSpikeFactor   = 3.5
	afterSpikeFactor = 1.6
	smallSpikeFactor = 2
	smallSpikeRef    = "reddit.com"
	// shortHistoryDays is the longest history that gets only the big spike, halfway back.
	shortHistoryDays = 30
	// aheadSpikeEveryDays is how often the big spike comes back in traffic ahead of today:
	// four weeks, so it lands on the same weekday and always inside a 30-day window.
	aheadSpikeEveryDays = 28
	noSpike             = -1
	// spikeReferrerShare is the share of a spike day's visits that come from the spike's referrer.
	spikeReferrerShare = 0.55
	// spikeIntent scales how often a visitor from the spike buys: they came to look, so the
	// spike shows in visits and sources but hardly in purchases.
	spikeIntent = 0.3

	// newsletterBoost is the extra traffic on newsletter day, as a share of the day's mean.
	newsletterBoost = 0.5
	// newsletterShare is the share of that day's visits that come from the newsletter.
	newsletterShare = newsletterBoost / (1 + newsletterBoost)
	// saleIntent scales how often visitors buy during a sale.
	saleIntent = 2.2
	// maxBuyChance keeps a scaled chance of buying below certain.
	maxBuyChance = 0.9

	spamDaysAgo   = 3
	spamRequests  = 48
	spamInterval  = 25 * time.Second
	spamVisitorID = 4242

	minRealtimeVisitors   = 3
	extraRealtimeVisitors = 4
	realtimeSpacingSecs   = 40

	growthStart    = 0.35
	weekendFactor  = 0.65
	julyFactor     = 0.7
	christmasDip   = 0.55
	bounceRate     = 0.45
	maxExtraPages  = 4
	minPageGapSecs = 10
	pageGapSecs    = 170
	// reopenRate is the share of page views after which the visitor leaves the tab open and
	// comes back past store.SessionTimeout, starting a second session.
	reopenRate     = 0.01
	maxReopenMins  = 60
	minEventDelay  = 5
	eventDelaySecs = 60

	// searchQuerySpread sets how far down searchQueries the search event reaches; most
	// searches use the first few.
	searchQuerySpread = 6
)

func withDefaults(o Options) Options {
	if o.Days <= 0 {
		o.Days = defaultDays
	}
	if o.DailyVisits <= 0 {
		o.DailyVisits = defaultDailyVisits
	}
	if o.Profile == nil {
		o.Profile = Blog
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	return o
}

// Seed inserts synthetic events for siteID and returns how many were written.
func Seed(ctx context.Context, st *store.Store, siteID string, o Options) (int, error) {
	o = withDefaults(o)
	quiet := !o.End.IsZero() && o.End.Before(o.Now)
	if quiet {
		o.Now = o.End
	}
	r := o.Rand
	if r == nil {
		r = rand.New(rand.NewPCG(1, 2)) //nolint:gosec // synthetic test data, not security-sensitive
	}

	now := o.Now.In(o.Location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, o.Location)
	written, err := seedHistory(ctx, st, r, siteID, o, today)
	if err != nil {
		return written, err
	}

	if o.Spam && o.Days > spamDaysAgo {
		spam, err := seedSpam(ctx, st, r, siteID, o, today.AddDate(0, 0, -spamDaysAgo))
		written += spam
		if err != nil {
			return written, err
		}
	}
	// Traffic ahead of Now fills Realtime as its time comes.
	if quiet || o.Ahead > 0 {
		return written, nil
	}

	realtime, err := seedRealtime(ctx, st, r, siteID, o)
	written += realtime
	return written, err
}

// spikeDays are how many days before today the traffic spikes fall.
type spikeDays struct {
	big   int
	small int
}

func spikeDaysFor(days int) spikeDays {
	if days <= shortHistoryDays {
		return spikeDays{big: days / 2, small: noSpike}
	}
	return spikeDays{big: bigSpikeDaysAgo, small: days / 4}
}

func seedHistory(ctx context.Context, st *store.Store, r *rand.Rand, siteID string, o Options, today time.Time) (int, error) {
	spikes := spikeDaysFor(o.Days)
	written := 0
	for daysAgo := o.Days - 1; daysAgo >= -o.Ahead; daysAgo-- {
		day := today.AddDate(0, 0, -daysAgo)
		count, err := seedDay(ctx, st, r, siteID, o, day, daysAgo, spikes)
		written += count
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// seedDay writes one day's visits, some of them by visitors coming back the same day.
func seedDay(ctx context.Context, st *store.Store, r *rand.Rand, siteID string, o Options, day time.Time, daysAgo int, spikes spikeDays) (int, error) {
	mean, spikeRef := dayTraffic(o, day, daysAgo, spikes)
	newsletterDay := isNewsletterDay(o.Profile, day)
	if newsletterDay {
		mean *= 1 + newsletterBoost
	}
	dayIntent := buyingIntent(o.Profile, day)
	visits := int(math.Max(0, mean+r.NormFloat64()*mean*visitJitter))
	starts := visitStarts(r, day, visits, seedEnd(o))

	var seen []visitor
	written := 0
	for _, start := range starts {
		guest := newVisitor(r)
		src := pick(r, o.Profile.sources)
		if len(seen) > 0 && r.Float64() < returnRate {
			guest = seen[r.IntN(len(seen))]
			src = source{} // returning visitors mostly come back directly
		} else {
			seen = append(seen, guest)
		}
		if newsletterDay && r.Float64() < newsletterShare {
			src = o.Profile.newsletter
		}
		intent := dayIntent
		if spikeRef != "" && r.Float64() < spikeReferrerShare {
			src = source{ref: spikeRef}
			intent *= spikeIntent
		}
		count, err := visit(ctx, st, r, siteID, o, guest, start, src, intent)
		written += count
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// dayTraffic returns the expected number of visits on day and, on a spike day, the
// referrer behind the spike.
func dayTraffic(o Options, day time.Time, daysAgo int, spikes spikeDays) (float64, string) {
	mean := float64(o.DailyVisits) * dayFactor(day, daysAgo, o.Days)
	switch {
	case isBigSpike(daysAgo, spikes):
		return mean * bigSpikeFactor, o.Profile.spikeRef
	case isBigSpike(daysAgo+1, spikes):
		return mean * afterSpikeFactor, o.Profile.spikeRef // the long tail the day after
	case spikes.small != noSpike && daysAgo == spikes.small:
		return mean * smallSpikeFactor, smallSpikeRef
	}
	return mean, ""
}

// isNewsletterDay says whether p's newsletter goes out on day.
func isNewsletterDay(p *Profile, day time.Time) bool {
	return p.newsletter != (source{}) && day.Weekday() == p.newsletterDay
}

// buyingIntent scales how often visitors buy on day: more during p's sale.
func buyingIntent(p *Profile, day time.Time) float64 {
	if p.saleFrom == 0 {
		return 1
	}
	if day.Day() < p.saleFrom || day.Day() > p.saleTo {
		return 1
	}
	return saleIntent
}

// isBigSpike says whether the big spike falls daysAgo days before today. Ahead of today it
// comes back every few weeks, so "Last 30 days" shows one on any day of the year ahead.
func isBigSpike(daysAgo int, spikes spikeDays) bool {
	if daysAgo >= 0 {
		return daysAgo == spikes.big
	}
	return (spikes.big-daysAgo)%aheadSpikeEveryDays == 0
}

// seedEnd is the last moment Seed writes traffic for.
func seedEnd(o Options) time.Time {
	return o.Now.AddDate(0, 0, o.Ahead)
}

// visitStarts draws when each visit on day starts, leaving out any after until. They are
// sorted so returning visitors come back after their first visit.
func visitStarts(r *rand.Rand, day time.Time, visits int, until time.Time) []time.Time {
	starts := make([]time.Time, 0, visits)
	for range visits {
		hour := pickHour(r)
		second := r.IntN(int(time.Hour / time.Second))
		start := day.Add(time.Duration(hour)*time.Hour + time.Duration(second)*time.Second)
		if !start.After(until) {
			starts = append(starts, start)
		}
	}
	slices.SortFunc(starts, func(a, b time.Time) int { return a.Compare(b) })
	return starts
}

// pickHour draws an hour of the day, weighted by hourly.
func pickHour(r *rand.Rand) int {
	remaining := r.Float64() * hourTotal
	for hour, weight := range hourly {
		remaining -= weight
		if remaining < 0 {
			return hour
		}
	}
	return 0
}

// seedRealtime adds a few visitors right now, so the realtime counter shows something.
func seedRealtime(ctx context.Context, st *store.Store, r *rand.Rand, siteID string, o Options) (int, error) {
	visitors := minRealtimeVisitors + r.IntN(extraRealtimeVisitors)
	written := 0
	for i := range visitors {
		secondsAgo := i*realtimeSpacingSecs + r.IntN(realtimeSpacingSecs)
		start := o.Now.Add(-time.Duration(secondsAgo) * time.Second)
		guest := newVisitor(r)
		src := pick(r, o.Profile.sources)
		intent := buyingIntent(o.Profile, start.In(o.Location))
		count, err := visit(ctx, st, r, siteID, o, guest, start, src, intent)
		written += count
		if err != nil {
			return written, err
		}
	}
	return written, nil
}

// seedSpam adds a scanner probing for well-known admin paths: one visitor, a few dozen
// page views in twenty minutes at night.
func seedSpam(ctx context.Context, st *store.Store, r *rand.Rand, siteID string, o Options, day time.Time) (int, error) {
	paths := []string{"/wp-login.php", "/.env", "/xmlrpc.php", "/wp-admin/", "/.git/config", "/phpmyadmin/"}
	start := day.Add(3*time.Hour + 12*time.Minute)
	written := 0
	for i := range spamRequests {
		ev := store.Event{
			SiteID:    siteID,
			Time:      start.Add(time.Duration(i) * spamInterval),
			Type:      "pageview",
			Hostname:  o.Hostname,
			Path:      paths[r.IntN(len(paths))],
			Country:   "US",
			Browser:   "Chrome",
			OS:        "Linux",
			Device:    "desktop",
			VisitorID: spamVisitorID,
		}
		if err := st.InsertEvent(ctx, ev); err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}

// dayFactor scales traffic for a day daysAgo days before today: growth over the period that
// levels off after today, quieter weekends, a summer dip and a quiet Christmas.
func dayFactor(day time.Time, daysAgo, days int) float64 {
	progress := float64(days-max(daysAgo, 0)) / float64(days)
	factor := growthStart + (1-growthStart)*progress
	weekday := day.Weekday()
	if weekday == time.Saturday || weekday == time.Sunday {
		factor *= weekendFactor
	}
	month := day.Month()
	dayOfMonth := day.Day()
	switch {
	case month == time.July:
		factor *= julyFactor
	case month == time.December && dayOfMonth >= 20, month == time.January && dayOfMonth <= 2:
		factor *= christmasDip
	}
	return factor
}

func newVisitor(r *rand.Rand) visitor {
	id := r.Int64()
	country := pick(r, countries)
	visitorClient := pick(r, clients)
	return visitor{id: id, country: country, client: visitorClient}
}

func visitHost(r *rand.Rand, p *Profile, domain string) string {
	if len(p.hostPrefixes) == 0 {
		return domain
	}
	return pick(r, p.hostPrefixes) + domain
}

// visit writes the part of one session that falls before seedEnd.
func visit(ctx context.Context, st *store.Store, r *rand.Rand, siteID string, o Options, v visitor, start time.Time, src source, intent float64) (int, error) {
	written := 0
	for _, ev := range visitEvents(r, siteID, o.Hostname, o.Profile, v, start, src, intent) {
		if ev.Time.After(seedEnd(o)) {
			continue
		}
		if err := st.InsertEvent(ctx, ev); err != nil {
			return written, err
		}
		written++
	}
	return written, nil
}

// visitEvents builds one session: an entry page view, maybe more page views,
// and occasionally custom or outbound-link events. intent scales how often the visitor buys.
func visitEvents(r *rand.Rand, siteID, hostname string, p *Profile, v visitor, start time.Time, src source, intent float64) []store.Event {
	base := store.Event{
		SiteID:    siteID,
		Hostname:  visitHost(r, p, hostname),
		Country:   v.country,
		Browser:   v.client.browser,
		OS:        v.client.os,
		Device:    v.client.device,
		VisitorID: v.id,
	}

	pages := 1
	if r.Float64() > bounceRate {
		pages += 1 + r.IntN(maxExtraPages)
	}

	var events []store.Event
	at := start
	path := pick(r, p.entryPages)
	for i := range pages {
		ev := base
		ev.Time = at
		ev.Type = "pageview"
		ev.Path = path
		if i == 0 {
			ev.ReferrerHost = src.ref
			ev.UTMSource = src.utmSource
			ev.UTMMedium = src.utmMedium
			ev.UTMCampaign = src.utmCampaign
		}
		events = append(events, ev)
		if custom, ok := maybeEvent(r, base, path, at, intent); ok {
			events = append(events, custom)
		}
		gap := time.Duration(minPageGapSecs+r.IntN(pageGapSecs)) * time.Second
		if r.Float64() < reopenRate {
			gap = store.SessionTimeout + time.Duration(1+r.IntN(maxReopenMins))*time.Minute
		}
		at = at.Add(gap)
		path = pick(r, p.nextPages)
	}
	return events
}

// Live keeps visits arriving for siteID until ctx is done, at the rate Seed would give
// the current hour, but at least liveFloor a minute so Realtime always has something to
// show. Each event is written when its time comes, not ahead of time.
func Live(ctx context.Context, st *store.Store, siteID string, o Options) error {
	o = withDefaults(o)
	r := o.Rand
	if r == nil {
		r = rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 3)) //nolint:gosec // synthetic test data, not security-sensitive
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var queue []store.Event
	last := time.Now()
	for {
		var now time.Time
		select {
		case <-ctx.Done():
			return nil
		case now = <-tick.C:
		}
		arrivals := poisson(r, liveRate(o, now)*now.Sub(last).Minutes())
		for range arrivals {
			guest := newVisitor(r)
			src := pick(r, o.Profile.sources)
			intent := buyingIntent(o.Profile, now.In(o.Location))
			queue = append(queue, visitEvents(r, siteID, o.Hostname, o.Profile, guest, now, src, intent)...)
		}
		last = now
		slices.SortFunc(queue, func(a, b store.Event) int { return a.Time.Compare(b.Time) })
		due := 0
		for due < len(queue) && !queue[due].Time.After(now) {
			if err := st.InsertEvent(ctx, queue[due]); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
			due++
		}
		queue = queue[due:]
	}
}

// liveFloor is the fewest new visits a minute Live sends.
const liveFloor = 1.0

// liveRate is the expected number of new visits a minute at t.
func liveRate(o Options, t time.Time) float64 {
	local := t.In(o.Location)
	perDay := float64(o.DailyVisits) * dayFactor(local, 0, o.Days)
	return math.Max(liveFloor, perDay*hourly[local.Hour()]/hourTotal/60)
}

// poisson draws how many visits start in an interval where mean are expected.
func poisson(r *rand.Rand, mean float64) int {
	limit := math.Exp(-mean)
	product := r.Float64()
	count := 0
	for product > limit {
		product *= r.Float64()
		count++
	}
	return count
}

// maybeEvent returns the custom event a page view at path sometimes leads to, if it does.
// intent scales the chance of the events that are a purchase.
func maybeEvent(r *rand.Rand, base store.Event, path string, at time.Time, intent float64) (store.Event, bool) {
	ev := base
	ev.Type = "event"
	ev.Path = path
	ev.Time = at.Add(time.Duration(minEventDelay+r.IntN(eventDelaySecs)) * time.Second)
	roll := r.Float64()
	switch {
	case path == "/contact" && roll < 0.3:
		ev.Name = "contact-submit"
		ev.Props = map[string]string{"topic": pick(r, contactTopics)}
	case path == "/" && roll < 0.04:
		ev.Name = "newsletter-signup"
		ev.Props = map[string]string{"position": pick(r, newsletterPositions)}
	case path == "/pricing" && roll < 0.15:
		plan := pick(r, plans)
		seats := pick(r, seatCounts)
		ev.Name = "plan-selected"
		ev.Props = map[string]string{"plan": plan, "seats": seats}
	case path == "/pricing" && roll < 0.25:
		ev.Name = "signup-start" // an event without properties
	case strings.HasPrefix(path, "/products/") && roll < buyChance(0.12, intent):
		ev.Name = "add-to-cart"
		ev.Props = map[string]string{"product": strings.TrimPrefix(path, "/products/")}
	case path == "/checkout" && roll < buyChance(0.55, intent):
		ev.Name = "checkout-complete"
		ev.Props = map[string]string{"payment": pick(r, paymentMethods)}
	case path == "/subscriptions" && roll < buyChance(0.1, intent):
		ev.Name = "subscribe"
		ev.Props = map[string]string{"plan": pick(r, subscriptionPlans)}
	case strings.HasPrefix(path, "/docs/") && roll < 0.05:
		ev.Name = "search"
		ev.Props = map[string]string{"query": searchQuery(r)}
	case (strings.HasPrefix(path, "/blog/") || strings.HasPrefix(path, "/docs/")) && roll < 0.08:
		ev.Name = "copy-code"
		ev.Props = map[string]string{"lang": pick(r, codeLanguages)}
	case roll < 0.06:
		ev.Name = "outbound-link"
		ev.Props = map[string]string{"url": pick(r, outboundURLs)}
	default:
		return ev, false
	}
	return ev, true
}

// buyChance is chance scaled by intent, never quite certain.
func buyChance(chance, intent float64) float64 {
	return math.Min(maxBuyChance, chance*intent)
}

// searchQuery draws a search term, most often one of the first few in searchQueries.
func searchQuery(r *rand.Rand) string {
	index := int(r.ExpFloat64() * searchQuerySpread)
	return searchQueries[min(len(searchQueries)-1, index)]
}
