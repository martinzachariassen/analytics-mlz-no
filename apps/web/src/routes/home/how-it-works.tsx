import { EyeOff } from "lucide-react"
import type { CSSProperties } from "react"

import { DOCS } from "./links"
import { Code, hangingIndent, Section } from "./shared"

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

const NEVER_STORED = [
  "IP addresses, in the database or the server's own logs",
  "Raw user agents. Only the derived browser, OS and device",
  "Query strings, in-page anchors and referrer paths",
]

const VISITOR_NOTE = "daily hash"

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
      lede={
        <>
          The IP address and user agent are read once, in memory, to work out a
          country, a browser and a daily visitor hash. Then they are thrown
          away. Only one small row reaches the database; every field it can hold
          is listed in{" "}
          <a href={`${DOCS}/privacy.md`} className="link text-accent-deep">
            docs/privacy.md
          </a>
          .
        </>
      }
    >
      <div className="flex flex-col gap-8">
        <div className="grid gap-4 md:grid-cols-2">
          <ReceivedRequest />
          <StoredRow />
        </div>
        <NeverStored />
      </div>
    </Section>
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
          <span
            key={key}
            className="block"
            style={hangingIndent(REQUEST_KEY_WIDTH + 1)}
          >
            <span
              className="strike box-decoration-clone"
              style={strikeOrder(index)}
            >
              {key.padEnd(REQUEST_KEY_WIDTH)}{" "}
              <span className={breakAnywhereIfNoSpaces(value)}>{value}</span>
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
            style={{
              ...hangingIndent(STORED_KEY_WIDTH + 1),
              ...afterStrikes(index),
            }}
          >
            {key.padEnd(STORED_KEY_WIDTH)}{" "}
            <span className="text-accent-deep">{value}</span>
            {key === "visitor" && (
              <>
                {" "}
                <span className="whitespace-nowrap text-fg-secondary">
                  {VISITOR_NOTE}
                </span>
              </>
            )}
          </span>
        ))}
      </Code>
    </figure>
  )
}

function NeverStored() {
  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-copy font-medium">Never stored</h3>
      <ul data-reveal="group" className="grid gap-2 sm:grid-cols-3">
        {NEVER_STORED.map((text) => (
          <li
            key={text}
            className="flex items-start gap-3 rounded-brand border bg-surface p-4 text-copy text-fg-secondary"
          >
            <EyeOff className="mt-0.5 size-4 shrink-0 text-accent-deep" />
            {text}
          </li>
        ))}
      </ul>
      <p className="max-w-[70ch] text-sm leading-relaxed text-fg-muted">
        A reverse proxy or hosting platform may log IP addresses in its own
        access logs, outside the application's control. Check or turn those off
        if you want no IP addresses anywhere.
      </p>
    </div>
  )
}

/**
 * A URL has no space to wrap at, so the browser would move all of it below its key and leave
 * the key struck out alone on its line.
 */
function breakAnywhereIfNoSpaces(value: string): string | undefined {
  if (value.includes(" ")) {
    return undefined
  }
  return "break-all"
}

/** Strikes the received lines out one after the other. */
function strikeOrder(index: number): CSSProperties {
  return { "--strike": index } as CSSProperties
}

/** The stored row fills in while the received lines are struck out. */
function afterStrikes(index: number): CSSProperties {
  return { "--i": STORED_ROW_FIRST_STEP + index } as CSSProperties
}
