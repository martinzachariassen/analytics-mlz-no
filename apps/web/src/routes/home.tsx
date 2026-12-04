import { useQuery } from "@tanstack/react-query"
import {
  ArrowRight,
  CalendarOff,
  CircleAlert,
  Container,
  Cpu,
  Database,
  DatabaseBackup,
  EyeOff,
  FileSpreadsheet,
  Globe,
  Hourglass,
  Link2Off,
  ListFilter,
  type LucideIcon,
  Moon,
  MousePointerClick,
  Radio,
  Scale,
  Sun,
  Tag,
  Target,
  TrendingUp,
} from "lucide-react"
import type { ReactNode } from "react"
import { Link, Navigate, useSearchParams } from "react-router"

import { Wordmark } from "@/components/brand-mark"
import { Delta } from "@/components/delta"
import { GitHubIcon } from "@/components/github-icon"
import { useTheme } from "@/components/theme-provider"

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { api } from "@/lib/api"

const REPO = "https://github.com/martinzachariassen/analytics-mlz-no"
const DOCS = `${REPO}/blob/main/docs`

// Error codes set by the server's OAuth callback (?auth_error=…).
const AUTH_ERRORS: Record<string, string> = {
  not_allowed:
    "This GitHub account is not allowed to sign in. Ask the owner to add you to ALLOWED_GITHUB_USERS (as username:id the first time).",
  conflict: "This GitHub username is already linked to a different account.",
  denied: "Sign-in was cancelled.",
  state: "The sign-in link expired. Please try again.",
  failed: "Sign-in failed. Please try again.",
}

// Each figure must stay true without anyone remembering to update it: the script size is
// the CI budget (apps/tracker/check-size.mjs), not a measurement.
const FACTS = [
  ["< 1.1 KB", "tracking script, gzipped"],
  ["0", "cookies"],
  ["1", "Go binary and a SQLite file"],
  ["MIT", "open source licence"],
] as const

const FLOW: { icon: LucideIcon; title: string; text: ReactNode }[] = [
  {
    icon: Globe,
    title: "Browser",
    text: (
      <>
        The script sends <InlineCode>POST /api/event</InlineCode> with the site,
        the page and the referrer's host. No query string, except{" "}
        <InlineCode>utm_*</InlineCode> tags.
      </>
    ),
  },
  {
    icon: ListFilter,
    title: "Filter",
    text: "Rate limits, known bots dropped, and the site, URL and Origin must belong together.",
  },
  {
    icon: Cpu,
    title: "Reduce, in memory",
    text: "IP address to country. User agent to browser, OS and device. Both to a daily visitor hash.",
  },
  {
    icon: Database,
    title: "Store",
    text: (
      <>
        One row in SQLite, without the IP address or the user agent. The browser
        gets <InlineCode>202 Accepted</InlineCode>.
      </>
    ),
  },
]

const REQUEST = [
  ["ip", "203.0.113.42"],
  ["user-agent", "Mozilla/5.0 (Macintosh; …) Firefox/146.0"],
  ["url", "/pricing?ref=newsletter"],
  ["referrer", "https://news.ycombinator.com/item?id=…"],
] as const

const STORED_ROW = [
  ["path", "/pricing"],
  ["referrer", "news.ycombinator.com"],
  ["country", "NO"],
  ["browser", "Firefox · macOS · desktop"],
  ["visitor", "5c1e9a0f7d3b2e61"],
] as const

const SALTS = [
  ["Tuesday", "Deleted just after midnight UTC", true],
  ["Wednesday", "Deleted just after midnight UTC", true],
  ["Thursday", "In use today, random", false],
] as const

const COUNTING = [
  {
    icon: CalendarOff,
    title: "Not linkable across days",
    text: "Without yesterday's salt, yesterday's ids cannot be recomputed or tied to today's.",
  },
  {
    icon: Link2Off,
    title: "Not linkable across sites",
    text: "The site id is part of the hash, so one person has a different id on every site.",
  },
  {
    icon: Scale,
    title: "The trade-off",
    text: "Someone who visits on three days counts as three visitors. Uniques over several days are the sum of daily uniques.",
  },
]

// Mirrors the table in docs/privacy.md: change both together.
const STORED = [
  ["Time", "When the event arrived"],
  ["Hostname, path", "Of the page. No query string, except utm_* tags"],
  ["Referrer", "Hostname only, and only from another site"],
  ["UTM source, medium, campaign", "Read from the page URL"],
  ["Country", "Two-letter code from a local database. No city or region"],
  [
    "Browser, OS, device",
    "Derived from the user agent, e.g. Firefox, macOS, mobile",
  ],
  ["Visitor id", "A one-way hash with a salt deleted every day"],
  ["Session id", "Random, reused while the visitor stays active (30 minutes)"],
  [
    "Event name and properties",
    "Only what you send with data-mlz-event or mlz.track()",
  ],
  ["Outbound links", "Origin and path of the link, nothing after it"],
] as const

const NEVER_STORED = [
  "IP addresses, in the database or the server's own logs",
  "Raw user agents. Only the derived browser, OS and device",
  "Query strings, fragments and referrer paths",
]

const QUESTIONS = [
  {
    icon: Radio,
    title: "Who is here right now?",
    text: "Realtime: visitors in the last five minutes, the pages they are on and where they came from.",
  },
  {
    icon: TrendingUp,
    title: "Is this better than last month?",
    text: "Every number compares with the previous period, or with the same dates last year.",
  },
  {
    icon: Target,
    title: "Did the launch convert?",
    text: "Goals on an event or a page (/blog/* matches every post), with conversion rate and its change.",
  },
  {
    icon: MousePointerClick,
    title: "Where does this page's traffic come from?",
    text: "Click any value to filter the whole dashboard by it, or open its detail sheet.",
  },
  {
    icon: Tag,
    title: "Which plan do people pick?",
    text: "Custom events with properties, from one HTML attribute or mlz.track().",
  },
  {
    icon: FileSpreadsheet,
    title: "Can I take it to a spreadsheet?",
    text: "Every report exports CSV with the current period, filters and comparison.",
  },
]

const STEPS = [
  {
    title: "Add your site",
    text: "Give it a name and a domain in the dashboard.",
  },
  {
    title: "Paste one line",
    text: "Put the script tag in your site's <head>. No configuration needed.",
  },
  {
    title: "Watch the numbers",
    text: "Visitors, pages, sources and events show up within seconds. Single-page apps are tracked without extra code.",
  },
]

const HOSTING = [
  {
    icon: Container,
    title: "Anywhere Docker runs",
    text: "A VPS, a home server or Cloud Run. Terraform for Google Cloud is included.",
  },
  {
    icon: DatabaseBackup,
    title: "Backed up continuously",
    text: "Litestream copies the SQLite file to object storage and restores it when the database is missing.",
  },
  {
    icon: Hourglass,
    title: "Your retention",
    text: "Keep events forever or set RETENTION_DAYS. Purge a site's events from the command line.",
  },
]

const LIMITS = [
  [
    "Returning visitors across days",
    "The visitor id resets every day, by design.",
  ],
  [
    "Funnels, session replay, click heatmaps",
    "Not built. Funnels are on the roadmap, not yet scheduled.",
  ],
  [
    "Sign-in without GitHub, or separate teams",
    "GitHub sign-in with one allowlist, and every user sees every site. Another identity provider is planned.",
  ],
  [
    "Several server instances",
    "One instance and one SQLite file: simple to run, not built to scale out.",
  ],
  [
    "A configuration that never changes",
    "Before 1.0, configuration and schema can still change between minor versions.",
  ],
] as const

const FAQ: { q: string; a: ReactNode }[] = [
  {
    q: "Do I need a cookie banner?",
    a: "mlz sets no cookies and stores no personal data, which in most jurisdictions means no consent banner is needed for this kind of measurement. That is not legal advice; check the rules that apply to you.",
  },
  {
    q: "Why not just read my server logs?",
    a: "Logs count bots, assets and prefetches, and keep full IP addresses. mlz drops known bots, counts page changes in single-page apps, records goals and custom events, and never writes an IP address to disk.",
  },
  {
    q: "Where does the country come from?",
    a: "A local DB-IP Lite database. The lookup happens on your server, the IP address never leaves it, and only the two-letter country is kept.",
  },
  {
    q: "Can I exclude my own visits?",
    a: (
      <>
        Yes. Run{" "}
        <InlineCode>localStorage.setItem("mlz_ignore", "true")</InlineCode> in
        the browser console on your site, and the script sends nothing from that
        browser.
      </>
    ),
  },
  {
    q: "Can I get my data out, or delete it?",
    a: (
      <>
        Every report has a CSV export.{" "}
        <InlineCode>analytics events purge</InlineCode> deletes events, and{" "}
        <InlineCode>RETENTION_DAYS</InlineCode> deletes old ones automatically.
      </>
    ),
  },
]

/**
 * Public home page: what this is, how it counts, and how to sign in. It renders immediately,
 * without waiting for the session check; signed-in visitors go on to their sites.
 */
export function HomePage() {
  const [params] = useSearchParams()
  const me = useQuery({ queryKey: ["me"], queryFn: api.me, retry: false })
  const config = useQuery({
    queryKey: ["auth-config"],
    queryFn: api.authConfig,
  })

  if (me.isSuccess) return <Navigate to="/sites" replace />

  const error = params.get("auth_error")
  const github = config.data?.providers.includes("github")
  // Local development (DEV_LOGIN=1): one click, no account needed.
  const dev = config.data?.providers.includes("dev")
  // Absolute on PUBLIC_URL: the OAuth callback only works on that host, and the dashboard is
  // also served on others (the tracker alias, the web.app address).
  const loginURL = (provider: string) =>
    `${config.data?.public_url ?? ""}/api/auth/${provider}/login`

  const signIn = (
    <div className="flex flex-col gap-3">
      {error && (
        <Alert variant="destructive">
          <CircleAlert />
          <AlertTitle>Could not sign in</AlertTitle>
          <AlertDescription>
            {Object.hasOwn(AUTH_ERRORS, error)
              ? AUTH_ERRORS[error]
              : AUTH_ERRORS.failed}
          </AlertDescription>
        </Alert>
      )}
      {config.isPending && <Skeleton className="h-10 w-56" />}
      {config.isError && (
        <p className="text-sm text-destructive">
          Could not reach the server. Is it running?
        </p>
      )}
      {config.isSuccess && !github && !dev && (
        <Alert>
          <CircleAlert />
          <AlertTitle>Sign-in is not configured</AlertTitle>
          <AlertDescription>
            Set GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET and ALLOWED_GITHUB_USERS
            on the server.
          </AlertDescription>
        </Alert>
      )}
      <div className="flex flex-wrap gap-3">
        {dev && (
          <Button asChild size="lg" className="group">
            <a href={loginURL("dev")}>
              Open demo dashboard
              <ArrowRight className="transition-transform group-hover:translate-x-0.5" />
            </a>
          </Button>
        )}
        {github && (
          <Button asChild size="lg">
            {/* Full page navigation: the server redirects to GitHub. */}
            <a href={loginURL("github")}>
              <GitHubIcon />
              Sign in with GitHub
            </a>
          </Button>
        )}
        <Button asChild size="lg" variant="outline">
          <a href={REPO}>Self-host it</a>
        </Button>
      </div>
      {dev && (
        <p className="max-w-[52ch] text-xs leading-relaxed text-fg-muted">
          No account or password needed: you will be signed in as{" "}
          <span className="font-medium">dev</span>. This only works when the
          server runs with{" "}
          <code className="rounded-sm bg-accent px-1 py-0.5 font-mono">
            DEV_LOGIN=1
          </code>{" "}
          on localhost.
        </p>
      )}
    </div>
  )

  return (
    <div className="landing relative isolate flex min-h-svh flex-col overflow-x-clip bg-background text-fg">
      {/* Behind the header and hero only. */}
      <div
        aria-hidden
        className="landing-grid absolute inset-x-0 top-0 -z-10 h-[960px]"
      />
      <header className="mx-auto flex w-full max-w-[1200px] items-center justify-between px-4 pt-7 pb-4 sm:px-8">
        <Link to="/">
          <Wordmark />
        </Link>
        <nav aria-label="Main" className="flex items-center gap-5 text-sm">
          {dev && (
            <span className="eyebrow max-sm:hidden">Local development</span>
          )}
          <a
            href="#how-it-works"
            className="text-fg-secondary hover:text-fg max-md:hidden"
          >
            How it works
          </a>
          <a
            href="#self-host"
            className="text-fg-secondary hover:text-fg max-md:hidden"
          >
            Self-host
          </a>
          <a
            href={REPO}
            aria-label="Source code on GitHub"
            className="text-fg-secondary hover:text-fg [&_svg]:size-5"
          >
            <GitHubIcon />
          </a>
          <ThemeToggle />
          {(dev || github) && (
            <Button asChild size="sm" variant="outline">
              <a href={loginURL(dev ? "dev" : "github")}>Sign in</a>
            </Button>
          )}
        </nav>
      </header>

      <main className="flex-1">
        <section className="mx-auto grid max-w-[1200px] items-center gap-14 px-4 pt-14 pb-20 sm:px-8 lg:grid-cols-[1.1fr_1fr] lg:pt-24 lg:pb-28">
          <div className="flex flex-col gap-7">
            <p className="rise flex items-center gap-2 self-start rounded-brand bg-tint px-3 py-2 text-xs font-medium text-fg-secondary">
              <span className="size-1.5 rounded-full bg-violet" />
              Cookie-free <span className="text-accent-deep">/</span>{" "}
              self-hosted <span className="text-accent-deep">/</span> open
              source
            </p>
            <h1
              className="display rise text-[44px] text-balance sm:text-[64px] lg:text-[76px]"
              style={{ "--i": 1 } as React.CSSProperties}
            >
              Honest numbers, <em>nothing</em> more.
            </h1>
            <p
              className="rise max-w-[46ch] text-[17px] leading-relaxed text-fg-secondary"
              style={{ "--i": 2 } as React.CSSProperties}
            >
              Visitors, pages, sources and goals for your sites, counted without
              cookies and without storing IP addresses. One Go binary and a
              SQLite file on your own server, so the data stays yours.
            </p>
            <div className="rise" style={{ "--i": 3 } as React.CSSProperties}>
              {signIn}
            </div>
            <dl
              className="rise grid grid-cols-2 gap-px overflow-hidden rounded-brand border bg-border sm:grid-cols-4"
              style={{ "--i": 4 } as React.CSSProperties}
            >
              {FACTS.map(([value, label]) => (
                <div
                  key={label}
                  className="flex flex-col-reverse gap-1 bg-surface p-4"
                >
                  <dt className="text-xs text-fg-muted">{label}</dt>
                  <dd className="figure text-[22px] whitespace-nowrap">
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
          </div>
          <div className="rise" style={{ "--i": 5 } as React.CSSProperties}>
            <DashboardPreview />
          </div>
        </section>

        <Section
          id="how-it-works"
          eyebrow="How it works"
          title={
            <>
              What happens to <em>one</em> page view
            </>
          }
          lede="The IP address and user agent are read once, in memory, to work out a country, a browser and a daily visitor hash. Then they are thrown away. Only one small row reaches the database."
        >
          <div className="flex flex-col gap-8">
            <ol className="grid gap-px overflow-hidden rounded-brand border bg-border sm:grid-cols-2 xl:grid-cols-4">
              {FLOW.map(({ icon, title, text }, i) => (
                <li key={title} className="flex flex-col gap-2 bg-surface p-5">
                  <span className="flex items-center justify-between">
                    <IconTile icon={icon} />
                    <span className="eyebrow text-accent-deep">
                      {String(i + 1).padStart(2, "0")}
                    </span>
                  </span>
                  <h3 className="font-medium">{title}</h3>
                  <p className="text-sm leading-relaxed text-fg-secondary">
                    {text}
                  </p>
                </li>
              ))}
            </ol>
            <div className="grid gap-4 md:grid-cols-2">
              <figure className="flex flex-col gap-2">
                <figcaption className="text-xs text-fg-muted">
                  What the server receives (example)
                </figcaption>
                <Code>
                  {REQUEST.map(([k, v]) => (
                    <span key={k} className="block text-fg-muted line-through">
                      {k.padEnd(11)} {v}
                    </span>
                  ))}
                </Code>
              </figure>
              <figure className="flex flex-col gap-2">
                <figcaption className="text-xs text-fg-muted">
                  The row it stores
                </figcaption>
                <Code highlight>
                  {STORED_ROW.map(([k, v]) => (
                    <span key={k} className="block">
                      {k.padEnd(9)}{" "}
                      <span className="text-accent-deep">{v}</span>
                      {k === "visitor" && (
                        <span className="text-fg-secondary">
                          {" "}
                          rotates daily
                        </span>
                      )}
                    </span>
                  ))}
                </Code>
              </figure>
            </div>
          </div>
        </Section>

        <Section
          tint
          eyebrow="Counting visitors"
          title={
            <>
              A visitor id that <em>forgets</em> itself every night
            </>
          }
          lede="Visitors are counted with a hash instead of a cookie. The salt in it is random, replaced every UTC day, and the old one is deleted."
        >
          <div className="flex flex-col gap-6">
            <Code>
              visitor_id = <span className="text-accent-deep">SHA-256</span>
              (daily_salt, site_id, ip, user_agent){"\n"}
              <span className="text-fg-muted">
                {"           "}truncated to 63 bits
              </span>
            </Code>
            <ol className="grid gap-2 sm:grid-cols-3" aria-label="Daily salts">
              {SALTS.map(([day, text, gone]) => (
                <li
                  key={day}
                  className={`flex flex-col gap-1 rounded-brand border p-4 text-sm ${gone ? "bg-surface" : "border-transparent bg-tint"}`}
                >
                  <span
                    className={`font-mono text-xs ${gone ? "text-fg-muted line-through" : "text-accent-deep"}`}
                  >
                    salt {day}
                  </span>
                  <span className="text-fg-secondary">{text}</span>
                </li>
              ))}
            </ol>
            <Cards items={COUNTING} />
          </div>
        </Section>

        <Section
          eyebrow="What is stored"
          title={
            <>
              <em>Everything</em> the server keeps about a page view
            </>
          }
          lede={
            <>
              This is the whole list. The full version, with the reasons, is in{" "}
              <a
                href={`${DOCS}/privacy.md`}
                className="text-accent-deep underline underline-offset-4"
              >
                docs/privacy.md
              </a>
              .
            </>
          }
        >
          <div className="flex flex-col gap-8">
            <div className="overflow-hidden rounded-brand border">
              <table className="w-full text-left text-sm">
                <thead className="bg-surface-2 text-xs text-fg-muted">
                  <tr>
                    <th scope="col" className="px-4 py-2.5 font-medium">
                      Field
                    </th>
                    <th scope="col" className="px-4 py-2.5 font-medium">
                      Stored as
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {STORED.map(([field, how]) => (
                    <tr key={field} className="border-t align-top">
                      <th scope="row" className="px-4 py-2.5 font-medium">
                        {field}
                      </th>
                      <td className="px-4 py-2.5 text-fg-secondary">{how}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="flex flex-col gap-3">
              <h3 className="font-medium">Never stored</h3>
              <ul className="grid gap-2 sm:grid-cols-3">
                {NEVER_STORED.map((text) => (
                  <li
                    key={text}
                    className="flex items-start gap-3 rounded-brand border bg-surface p-4 text-sm text-fg-secondary"
                  >
                    <EyeOff className="mt-0.5 size-4 shrink-0 text-accent-deep" />
                    {text}
                  </li>
                ))}
              </ul>
              <p className="max-w-[70ch] text-xs leading-relaxed text-fg-muted">
                A reverse proxy or hosting platform may log IP addresses in its
                own access logs, outside the application's control. Check or
                turn those off if you want no IP addresses anywhere.
              </p>
            </div>
          </div>
        </Section>

        <Section
          tint
          eyebrow="The dashboard"
          title={
            <>
              Questions it <em>answers</em>
            </>
          }
          lede="Period, comparison and filters live in the URL, so any view can be bookmarked or shared with anyone else who can sign in. ⌘K and keyboard shortcuts cover the common actions."
        >
          <Cards items={QUESTIONS} columns="sm:grid-cols-2 xl:grid-cols-3" />
        </Section>

        <Section
          id="self-host"
          eyebrow="Setup"
          title={
            <>
              Running on <em>your</em> server in three commands
            </>
          }
        >
          <div className="flex flex-col gap-10">
            <Code>
              <span className="text-fg-muted">
                # 1. configure: PUBLIC_URL, a GitHub OAuth app, allowed users
              </span>
              {"\n"}cp deploy/docker/.env.example deploy/docker/.env{"\n"}
              <span className="text-fg-muted">
                # 2. start the server and dashboard
              </span>
              {"\n"}docker compose -f deploy/docker/docker-compose.yml up -d
              --build{"\n"}
              <span className="text-fg-muted">
                # 3. add a site, then copy its id into the script tag
              </span>
              {"\n"}docker compose -f deploy/docker/docker-compose.yml exec
              analytics analytics sites add -domain example.com
            </Code>
            <Cards items={HOSTING} />
            <div className="grid gap-10 md:grid-cols-2">
              <ol className="flex flex-col">
                {STEPS.map((st, i) => (
                  <li
                    key={st.title}
                    className="flex gap-5 border-b py-5 first:pt-0 last:border-0"
                  >
                    <span className="display text-[36px] text-accent-deep">
                      {i + 1}
                    </span>
                    <div className="flex flex-col gap-1">
                      <h3 className="font-medium">{st.title}</h3>
                      <p className="text-sm text-fg-secondary">{st.text}</p>
                    </div>
                  </li>
                ))}
              </ol>
              <div className="flex flex-col justify-center gap-3">
                <Code>
                  <span className="text-fg-muted">{"<!-- in <head> -->"}</span>
                  {"\n"}
                  {'<script defer src="https://t.example.com/api/script.js"'}
                  {"\n"}
                  {'        data-site="SITE_ID"></script>'}
                </Code>
                <Code>
                  <span className="text-fg-muted">{"<!-- a goal -->"}</span>
                  {"\n"}
                  {'<button data-mlz-event="signup">Sign up</button>'}
                </Code>
              </div>
            </div>
          </div>
        </Section>

        <Section
          eyebrow="Limits"
          title={
            <>
              When it is <em>not</em> the right tool
            </>
          }
        >
          <div className="overflow-hidden rounded-brand border">
            <table className="w-full text-left text-sm">
              <thead className="bg-surface-2 text-xs text-fg-muted">
                <tr>
                  <th scope="col" className="px-4 py-2.5 font-medium">
                    You need
                  </th>
                  <th scope="col" className="px-4 py-2.5 font-medium">
                    Why mlz won't do it
                  </th>
                </tr>
              </thead>
              <tbody>
                {LIMITS.map(([need, why]) => (
                  <tr key={need} className="border-t align-top">
                    <th scope="row" className="px-4 py-2.5 font-medium">
                      {need}
                    </th>
                    <td className="px-4 py-2.5 text-fg-secondary">{why}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Section>

        <Section
          eyebrow="FAQ"
          title={
            <>
              Questions people ask <em>first</em>
            </>
          }
        >
          <div className="flex flex-col">
            {FAQ.map(({ q, a }) => (
              <details key={q} className="group border-b py-4 first:pt-0">
                <summary className="cursor-pointer font-medium marker:text-fg-muted">
                  {q}
                </summary>
                <p className="mt-2 max-w-[70ch] text-sm leading-relaxed text-fg-secondary">
                  {a}
                </p>
              </details>
            ))}
          </div>
        </Section>

        <section className="border-t">
          <div className="mx-4 my-16 flex max-w-[1200px] flex-col items-start gap-6 rounded-brand bg-tint px-6 py-16 sm:mx-8 sm:px-12 xl:mx-auto">
            <p className="text-xs font-medium text-fg-secondary">
              Your data, your server
            </p>
            <p className="display max-w-[22ch] text-[36px] text-balance sm:text-[48px]">
              One small Go binary and a SQLite file.{" "}
              <em>Nothing shared with anyone.</em>
            </p>
            <div className="flex flex-wrap gap-3">
              <Button asChild size="lg">
                <a href={REPO}>
                  <GitHubIcon />
                  Get it on GitHub
                </a>
              </Button>
              <Button asChild size="lg" variant="outline">
                <a href={`${DOCS}/README.md`}>Read the docs</a>
              </Button>
            </div>
          </div>
        </section>
      </main>

      <footer className="border-t">
        <div className="mx-auto flex max-w-[1200px] flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-6 text-[11px] text-fg-muted sm:px-8">
          <span>
            mlz<span className="text-accent-deep">.</span> analytics —
            self-hosted, open source
          </span>
          <nav aria-label="Footer" className="flex flex-wrap gap-x-4 gap-y-1">
            <a href={`${DOCS}/README.md`} className="hover:text-fg">
              Docs
            </a>
            <a href={`${DOCS}/privacy.md`} className="hover:text-fg">
              Privacy
            </a>
            <a
              href={`${REPO}/blob/main/CHANGELOG.md`}
              className="hover:text-fg"
            >
              Changelog
            </a>
            <a href={REPO} className="hover:text-fg">
              GitHub
            </a>
          </nav>
          <span>IP geolocation by DB-IP (CC BY 4.0)</span>
        </div>
      </footer>
    </div>
  )
}

function Section({
  id,
  tint,
  eyebrow,
  title,
  lede,
  children,
}: {
  id?: string
  tint?: boolean
  eyebrow: string
  title: ReactNode
  lede?: ReactNode
  children: ReactNode
}) {
  return (
    <section
      id={id}
      className={`scroll-mt-6 border-t ${tint ? "bg-surface" : ""}`}
    >
      <div className="mx-auto grid max-w-[1200px] gap-10 px-4 py-20 sm:px-8 lg:grid-cols-[1fr_2fr]">
        <div className="flex flex-col gap-4">
          <p className="eyebrow flex items-center gap-2 text-accent-deep">
            <span className="h-px w-6 bg-violet" />
            {eyebrow}
          </p>
          <h2 className="display max-w-[14ch] text-[40px] text-balance sm:text-[48px]">
            {title}
          </h2>
          {lede && (
            <p className="max-w-[46ch] leading-relaxed text-fg-secondary">
              {lede}
            </p>
          )}
        </div>
        {children}
      </div>
    </section>
  )
}

function Cards({
  items,
  columns = "sm:grid-cols-3",
}: {
  items: { icon: LucideIcon; title: string; text: string }[]
  columns?: string
}) {
  return (
    <ul
      className={`grid gap-px self-start overflow-hidden rounded-brand border bg-border ${columns}`}
    >
      {items.map(({ icon, title, text }) => (
        <li key={title} className="flex flex-col gap-2 bg-surface p-5">
          <IconTile icon={icon} />
          <h3 className="font-medium">{title}</h3>
          <p className="text-sm leading-relaxed text-fg-secondary">{text}</p>
        </li>
      ))}
    </ul>
  )
}

function Code({
  children,
  highlight,
}: {
  children: ReactNode
  highlight?: boolean
}) {
  return (
    // Wraps instead of scrolling sideways: a scroll box would need keyboard focus (WCAG).
    <pre
      className={`rounded-brand border p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-anywhere text-fg ${highlight ? "border-transparent bg-tint" : "bg-surface-2"}`}
    >
      <code>{children}</code>
    </pre>
  )
}

function IconTile({ icon: Icon }: { icon: LucideIcon }) {
  return (
    <span className="grid size-8 place-items-center rounded-brand bg-tint text-accent-deep">
      <Icon aria-hidden className="size-4" />
    </span>
  )
}

/** The landing page has no user menu, so the theme switch sits in its header. */
function ThemeToggle() {
  const { resolvedTheme, toggleTheme } = useTheme()
  const dark = resolvedTheme === "dark"
  return (
    <Button
      size="icon-sm"
      variant="ghost"
      onClick={toggleTheme}
      aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
      title={dark ? "Light mode (D)" : "Dark mode (D)"}
      className="text-fg-secondary hover:text-fg"
    >
      {dark ? <Sun /> : <Moon />}
    </Button>
  )
}

function InlineCode({ children }: { children: ReactNode }) {
  return (
    <code className="rounded-sm bg-surface-2 px-1 py-0.5 font-mono text-[0.9em] wrap-anywhere">
      {children}
    </code>
  )
}

/** A static picture of the dashboard, so visitors know what they will get. Not real data. */
function DashboardPreview() {
  const values = [42, 48, 45, 60, 55, 50, 64, 70, 66, 61, 75, 82, 78, 90]
  const prev = [38, 40, 44, 41, 47, 45, 50, 52, 49, 55, 54, 58, 60, 62]
  const w = 400
  const h = 120
  const toPts = (vs: number[]) =>
    vs
      .map(
        (v, i) =>
          `${((i / (vs.length - 1)) * w).toFixed(1)},${(h - (v / 100) * h).toFixed(1)}`
      )
      .join(" ")
  const pts = toPts(values)
  return (
    <div
      aria-hidden
      className="pointer-events-none overflow-hidden rounded-brand border border-border-strong bg-surface shadow-(--shadow-pop) select-none"
    >
      <div className="flex items-center justify-between border-b px-5 py-4">
        <span className="display text-[26px]">example.com</span>
        <span className="eyebrow flex items-center gap-2 text-fg">
          <span className="size-1.5 rounded-full bg-accent-deep" />
          12 online
        </span>
      </div>
      <div className="grid grid-cols-3 border-b">
        {(
          [
            ["Visitors", "2,481", 2481, 2103, false],
            ["Page views", "6,904", 6904, 6164, false],
            ["Bounce", "41%", 0.41, 0.427, true],
          ] as const
        ).map(([label, value, current, previous, lowerIsBetter], i) => (
          <div
            key={label}
            className={`flex flex-col gap-2 p-4 ${i < 2 ? "border-r" : ""}`}
          >
            <span className="eyebrow">{label}</span>
            <span className="figure text-[26px]">{value}</span>
            <Delta
              plain
              className="self-start"
              current={current}
              previous={previous}
              lowerIsBetter={lowerIsBetter}
            />
          </div>
        ))}
      </div>
      <div className="px-5 pt-5">
        <svg
          viewBox={`0 0 ${w} ${h}`}
          className="h-28 w-full"
          preserveAspectRatio="none"
          aria-hidden="true"
        >
          <polygon
            points={`0,${h} ${pts} ${w},${h}`}
            fill="var(--accent)"
            opacity={0.16}
          />
          <polyline
            points={toPts(prev)}
            fill="none"
            stroke="var(--fg-muted)"
            strokeWidth={1.5}
            strokeDasharray="4 4"
            vectorEffect="non-scaling-stroke"
          />
          <polyline
            points={pts}
            fill="none"
            stroke="var(--accent-deep)"
            strokeWidth={2}
            vectorEffect="non-scaling-stroke"
          />
        </svg>
      </div>
      <div className="flex flex-col p-5 text-[13px]">
        {[
          ["google.com", 82, "1,204"],
          ["news.ycombinator.com", 54, "788"],
          ["github.com", 31, "452"],
        ].map(([name, pct, n], i) => (
          <div key={name} className="flex h-8 items-center gap-2">
            <span className="w-6 text-[11px] text-fg-muted">0{i + 1}</span>
            <span className="relative flex h-full flex-1 items-center">
              <span
                className="absolute inset-y-1 left-0 rounded-r-sm border-l-2 border-accent-deep bg-violet/15"
                style={{ width: `${pct}%` }}
              />
              <span className="relative px-2">{name}</span>
            </span>
            <span className="tnum w-12 text-right">{n}</span>
          </div>
        ))}
      </div>
    </div>
  )
}
