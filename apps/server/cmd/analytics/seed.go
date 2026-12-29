package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/config"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/devdata"
	"github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"
)

type demoGoal struct {
	kind  string
	value string
}

type demoSite struct {
	// id is fixed for the public demo's sites, so links to them keep working after a re-seed.
	// Empty draws a random one.
	id      string
	name    string
	domain  string
	profile *devdata.Profile
	goals   []demoGoal
	spam    bool

	// Average visits on a weekday. Zero leaves the site without any events.
	weekdayVisits int

	// Days since the last visit. A quiet site gets no live visits either.
	quietDays int

	// countedBy says what sends this site its real events, for a site that gets no synthetic ones.
	countedBy string
}

// demoSites together cover every dashboard feature (docs/development.md, "The demo data"). The first
// one is tracked by the demo page that `seed -live -demo` serves. No name may contain another
// demo site's name, because the e2e tests find sites by name.
var demoSites = []demoSite{
	{
		name:          "Fjord Labs Blog (demo)",
		domain:        "localhost",
		weekdayVisits: 80,
		profile:       devdata.Blog,
		goals: []demoGoal{
			{kind: "event", value: "newsletter-signup"},
			{kind: "event", value: "contact-submit"},
			{kind: "path", value: "/contact"},
			// Never visited, so one goal always shows zero conversions.
			{kind: "path", value: "/pricing/enterprise"},
		},
		spam: true,
	},
	{
		name:          "Fjord Labs Docs (demo)",
		domain:        "docs.localhost",
		weekdayVisits: 35,
		profile:       devdata.Docs,
		goals: []demoGoal{
			{kind: "event", value: "copy-code"},
			{kind: "path", value: "/docs/*"},
			{kind: "path", value: "/docs/*/install"},
		},
	},
	{
		name:          "Old Portfolio (demo)",
		domain:        "old.localhost",
		weekdayVisits: 12,
		profile:       devdata.Portfolio,
		quietDays:     45,
	},
	{
		name:   "Side Project (demo)",
		domain: "side.localhost",
	},
	// The landing page and `make demo` count their own visitors (TRACKER_SITE_ID), as mlz.no's
	// do in production. Fixed ids, because scripts/dev.sh and scripts/demo.sh name them.
	{
		id:        "devfrontpage",
		name:      "Landing page (local)",
		domain:    "landing.localhost",
		countedBy: "the landing page on http://landing.localhost:5173",
	},
	{
		id:        "devdemosite2",
		name:      "Live demo (local)",
		domain:    "demo.localhost",
		countedBy: "make demo on http://demo.localhost:8082",
	},
}

// publicDemoSites are the made-up sites of the public demo (`seed -public`, DEMO=1): a blog and
// a shop, with fictional domains under the reserved .example top-level domain.
var publicDemoSites = []demoSite{
	{
		id:            "fjordwriting",
		name:          "Fjord Labs Blog",
		domain:        "fjordlabs.example",
		weekdayVisits: 120,
		profile:       devdata.Blog,
		goals: []demoGoal{
			{kind: "event", value: "newsletter-signup"},
			{kind: "event", value: "contact-submit"},
			{kind: "path", value: "/contact"},
		},
	},
	{
		id:            "coffeeroasts",
		name:          "Nordlys Coffee",
		domain:        "nordlyscoffee.example",
		weekdayVisits: 200,
		profile:       devdata.Shop,
		goals: []demoGoal{
			{kind: "event", value: "checkout-complete"},
			{kind: "event", value: "subscribe"},
			{kind: "path", value: "/products/*"},
		},
	},
}

const demoReadHeaderTimeout = 5 * time.Second

const (
	defaultSeedDays = 730

	// The public demo's file is seeded once per release and then only read. A year back fills
	// "Last 12 months"; a year ahead keeps every period current until the next release.
	publicSeedDays      = 365
	publicSeedAheadDays = 365
)

// notifyContext is signal.NotifyContext; tests replace it to stop `seed -live` without a signal.
var notifyContext = signal.NotifyContext

type seedFlags struct {
	days     int
	ahead    int
	scale    float64
	reset    bool
	live     bool
	demoAddr string
	public   bool
}

// A seededSite is a demo site as it exists in the database, with the options used to fill it.
type seededSite struct {
	demo    demoSite
	id      string
	options devdata.Options
}

// seed fills the demo sites with synthetic traffic for local development. Demo sites that
// already exist keep their data unless -reset is given. With -live, new visits keep arriving
// until the command is interrupted, so Realtime has something to show. With -public it writes
// the public demo's file, with a year of traffic ahead, and freezes it for DEMO=1.
func seed(cfg config.Config, args []string) error {
	flags, err := parseSeedFlags(cfg, args)
	if err != nil {
		return err
	}

	ctx, stop := notifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if flags.public {
		return seedPublicDemo(ctx, cfg, flags)
	}

	// Listen before seeding, so a port that is taken fails at once.
	var demoListener net.Listener
	if flags.demoAddr != "" {
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", flags.demoAddr)
		if err != nil {
			return fmt.Errorf("demo site: %w", err)
		}
		defer func() { _ = listener.Close() }()
		demoListener = listener
	}

	st, closeStore, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeStore()

	seeded, err := seedDemoSites(ctx, st, cfg, flags)
	if err != nil {
		return err
	}

	if !flags.live {
		return nil
	}
	err = sendLiveVisits(ctx, st, seeded, demoListener)
	if err != nil {
		stop()
		return err
	}
	return nil
}

// seedPublicDemo writes the public demo's two sites and freezes the file, so DEMO=1 can open it
// immutable.
func seedPublicDemo(ctx context.Context, cfg config.Config, flags seedFlags) error {
	err := requireNewFile(cfg.DatabasePath)
	if err != nil {
		return err
	}

	st, err := store.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}

	_, err = seedDemoSites(ctx, st, cfg, flags)
	closeErr := st.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return store.Freeze(ctx, cfg.DatabasePath)
}

// requireNewFile refuses a file that holds data: seed -public adds its sites to whatever is there
// and then rewrites the file, which must never happen to a real database.
func requireNewFile(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		return fmt.Errorf("seed -public writes a new file, and %s already exists; delete it or set DATABASE_PATH to a new file", path)
	}
	return nil
}

func parseSeedFlags(cfg config.Config, args []string) (seedFlags, error) {
	flagSet := flag.NewFlagSet("seed", flag.ExitOnError)
	days := flagSet.Int("days", 0, fmt.Sprintf("days of history (default %d, or %d with -public)", defaultSeedDays, publicSeedDays))
	scale := flagSet.Float64("scale", 1, "multiply the amount of traffic")
	reset := flagSet.Bool("reset", false, "delete the demo sites and their events first (requires DEV_LOGIN=1)")
	live := flagSet.Bool("live", false, "after seeding, keep adding visits as they happen until interrupted")
	demoAddr := flagSet.String("demo", "", "with -live, also serve the demo page on this address, such as 127.0.0.1:8081")
	public := flagSet.Bool("public", false, "seed the public demo's two made-up sites instead of the development sites")
	err := parseFlags(flagSet, args)
	if err != nil {
		return seedFlags{}, err
	}

	if *reset && !cfg.DevLogin {
		return seedFlags{}, errors.New("seed -reset deletes sites and is only allowed with DEV_LOGIN=1")
	}
	// The server refuses DEV_LOGIN=1 unless it runs on localhost without GitHub sign-in, so this
	// keeps made-up traffic out of a production database.
	if !*public && !cfg.DevLogin {
		return seedFlags{}, errors.New("seed adds made-up traffic and is only allowed with DEV_LOGIN=1; seed -public writes a new file instead")
	}
	if *demoAddr != "" && !*live {
		return seedFlags{}, errors.New("seed -demo needs -live")
	}
	if *demoAddr != "" && *public {
		return seedFlags{}, errors.New("seed -demo tracks a development site and cannot be combined with -public")
	}
	if *live && *public {
		return seedFlags{}, errors.New("seed -live cannot be combined with -public: the public demo's file is only read, and already holds a year of traffic ahead")
	}

	flags := seedFlags{
		days:     *days,
		ahead:    0,
		scale:    *scale,
		reset:    *reset,
		live:     *live,
		demoAddr: *demoAddr,
		public:   *public,
	}
	if *public {
		flags.ahead = publicSeedAheadDays
	}
	if flags.days <= 0 && *public {
		flags.days = publicSeedDays
	}
	if flags.days <= 0 {
		flags.days = defaultSeedDays
	}
	return flags, nil
}

func seedDemoSites(ctx context.Context, st *store.Store, cfg config.Config, flags seedFlags) ([]seededSite, error) {
	list, err := st.ListSites(ctx)
	if err != nil {
		return nil, err
	}
	existingByDomain := map[string]store.Site{}
	for _, site := range list {
		existingByDomain[site.Domain] = site
	}

	sites := demoSites
	if flags.public {
		sites = publicDemoSites
	}

	seeded := make([]seededSite, 0, len(sites))
	for _, demo := range sites {
		options := seedOptions(demo, flags)

		existing, exists := existingByDomain[demo.domain]
		if exists && !flags.reset {
			err := keepDemoSite(ctx, st, cfg, flags, demo, existing)
			if err != nil {
				return nil, err
			}
			seeded = append(seeded, seededSite{demo: demo, id: existing.ID, options: options})
			continue
		}

		if exists {
			err := st.DeleteSite(ctx, existing.ID)
			if err != nil {
				return nil, err
			}
		}

		id, err := createDemoSite(ctx, st, demo, options)
		if err != nil {
			return nil, err
		}
		seeded = append(seeded, seededSite{demo: demo, id: id, options: options})
	}
	return seeded, nil
}

func seedOptions(demo demoSite, flags seedFlags) devdata.Options {
	scaledVisits := int(float64(demo.weekdayVisits) * flags.scale)

	options := devdata.Options{
		Days:        flags.days,
		Ahead:       flags.ahead,
		DailyVisits: max(1, scaledVisits),
		Hostname:    demo.domain,
		Profile:     demo.profile,
		Spam:        demo.spam,
	}
	if demo.quietDays > 0 {
		options.End = time.Now().AddDate(0, 0, -demo.quietDays)
	}
	return options
}

// keepDemoSite leaves an existing demo site's data alone, but brings its name up to date.
func keepDemoSite(ctx context.Context, st *store.Store, cfg config.Config, flags seedFlags, demo demoSite, existing store.Site) error {
	if existing.Name != demo.name {
		_, err := st.UpdateSite(ctx, existing.ID, store.SiteUpdate{Name: &demo.name})
		if err != nil {
			return err
		}
	}

	if flags.live {
		return nil
	}
	if demo.countedBy != "" {
		fmt.Printf("%s (%s) already exists, counted by %s.\n", demo.name, existing.ID, demo.countedBy)
		return nil
	}
	if demo.weekdayVisits == 0 {
		fmt.Printf("%s (%s) already exists, without events on purpose.\n", demo.name, existing.ID)
		return nil
	}
	fmt.Printf("%s (%s) already has data in %s; run with -reset to regenerate.\n",
		demo.name, existing.ID, cfg.DatabasePath)
	return nil
}

func createDemoSite(ctx context.Context, st *store.Store, demo demoSite, options devdata.Options) (string, error) {
	site, err := createSite(ctx, st, demo)
	if err != nil {
		return "", err
	}

	for _, goal := range demo.goals {
		_, err := st.CreateGoal(ctx, site.ID, goal.kind, goal.value)
		if err != nil {
			return "", err
		}
	}

	if demo.countedBy != "" {
		fmt.Printf("Created %s (%s, %s), counted by %s.\n", demo.name, site.ID, demo.domain, demo.countedBy)
		return site.ID, nil
	}
	if demo.weekdayVisits == 0 {
		fmt.Printf("Created %s (%s, %s) without events, to show a site waiting for its first one.\n",
			demo.name, site.ID, demo.domain)
		return site.ID, nil
	}

	started := time.Now()
	count, err := devdata.Seed(ctx, st, site.ID, options)
	if err != nil {
		return "", err
	}
	fmt.Printf("Seeded %s (%s, %s) with %d events over %d days back and %d ahead in %.1fs.\n",
		demo.name, site.ID, demo.domain, count, options.Days, options.Ahead, time.Since(started).Seconds())
	return site.ID, nil
}

func createSite(ctx context.Context, st *store.Store, demo demoSite) (store.Site, error) {
	if demo.id == "" {
		return st.CreateSite(ctx, demo.name, demo.domain)
	}
	return st.CreateSiteWithID(ctx, demo.id, demo.name, demo.domain)
}

// sendLiveVisits keeps adding visits to the active demo sites, and serves the demo page if a
// listener is given, until ctx is cancelled or one of them fails.
func sendLiveVisits(ctx context.Context, st *store.Store, seeded []seededSite, demoListener net.Listener) error {
	fmt.Println("Sending live visits to the demo sites; press Ctrl+C to stop.")

	results := make(chan error, len(seeded)+1)
	running := 0

	for _, site := range seeded {
		if site.demo.weekdayVisits == 0 || site.demo.quietDays > 0 {
			continue
		}
		running++
		go func() {
			results <- devdata.Live(ctx, st, site.id, site.options)
		}()
	}

	if demoListener != nil {
		running++
		go func() {
			results <- serveDemoPage(ctx, demoListener, seeded[0].id)
		}()
		fmt.Printf("Demo site: http://%s\n", demoListener.Addr())
	}

	for range running {
		err := <-results
		if err != nil {
			return err
		}
	}
	return nil
}

func serveDemoPage(ctx context.Context, listener net.Listener, siteID string) error {
	srv := &http.Server{
		Handler:           devdata.Demo(siteID),
		ReadHeaderTimeout: demoReadHeaderTimeout,
	}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()

	err := srv.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("demo site: %w", err)
}
