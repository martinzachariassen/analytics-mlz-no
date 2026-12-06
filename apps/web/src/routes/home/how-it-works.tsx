import { Cpu, Database, Globe, ListFilter, type LucideIcon } from "lucide-react"
import type { CSSProperties, ReactNode } from "react"

import { Code, IconTile, InlineCode, Section } from "./shared"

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

const VISITOR_NOTE = "rotates daily"

// Pads every key to the longest one in its list, so the values line up in a column.
const REQUEST_KEY_WIDTH = 11
const STORED_KEY_WIDTH = 9

// Stagger steps (index.css --motion-stagger) before the stored row's first line appears.
const STORED_ROW_FIRST_STEP = 4

export function HowItWorks() {
  return (
    <Section
      id="how-it-works"
      eyebrow="How it works"
      title="What happens to one page view"
      lede="The IP address and user agent are read once, in memory, to work out a country, a browser and a daily visitor hash. Then they are thrown away. Only one small row reaches the database."
    >
      <div className="flex flex-col gap-8">
        <FlowSteps />
        <div className="grid gap-4 md:grid-cols-2">
          <ReceivedRequest />
          <StoredRow />
        </div>
      </div>
    </Section>
  )
}

function FlowSteps() {
  return (
    <ol
      data-reveal
      className="grid gap-px overflow-hidden rounded-brand border bg-border sm:grid-cols-2 xl:grid-cols-4"
    >
      {FLOW.map(({ icon, title, text }, index) => (
        <li key={title} className="flex flex-col gap-2 bg-surface p-5">
          <span className="flex items-center justify-between">
            <IconTile icon={icon} />
            <span className="eyebrow text-accent-deep">
              {String(index + 1).padStart(2, "0")}
            </span>
          </span>
          <h3 className="mt-2 text-copy font-medium">{title}</h3>
          <p className="text-copy text-fg-secondary">{text}</p>
        </li>
      ))}
    </ol>
  )
}

function ReceivedRequest() {
  return (
    <figure data-reveal className="flex flex-col gap-2">
      <figcaption className="text-sm text-fg-muted">
        What the server receives (example)
      </figcaption>
      <Code>
        {REQUEST.map(([key, value], index) => (
          <span key={key} className="block">
            <span
              className="strike box-decoration-clone"
              style={strikeOrder(index)}
            >
              {key.padEnd(REQUEST_KEY_WIDTH)} {value}
            </span>
          </span>
        ))}
      </Code>
    </figure>
  )
}

function StoredRow() {
  return (
    <figure data-reveal className="flex flex-col gap-2">
      <figcaption className="text-sm text-fg-muted">
        The row it stores
      </figcaption>
      <Code highlight>
        {STORED_ROW.map(([key, value], index) => (
          <span
            key={key}
            data-reveal
            className="block"
            style={afterStrikes(index)}
          >
            {key.padEnd(STORED_KEY_WIDTH)}{" "}
            <span className="text-accent-deep">{value}</span>
            {key === "visitor" && (
              <span className="text-fg-secondary"> {VISITOR_NOTE}</span>
            )}
          </span>
        ))}
      </Code>
    </figure>
  )
}

/** Strikes the received lines out one after the other. */
function strikeOrder(index: number): CSSProperties {
  return { "--strike": index } as CSSProperties
}

/** The stored row fills in while the received lines are struck out. */
function afterStrikes(index: number): CSSProperties {
  return { "--i": STORED_ROW_FIRST_STEP + index } as CSSProperties
}
