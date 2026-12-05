import { EyeOff } from "lucide-react"

import { DOCS } from "./links"
import { RowTable, Section } from "./shared"

// Mirrors the table in docs/privacy.md: change both together.
const STORED = [
  ["Time", "When the event arrived"],
  [
    "Hostname, path",
    "Of the page: the hostname lowercased, without www. No query string or anchor; a #/route only for hash routers",
  ],
  ["Referrer", "Hostname only, and only from another site"],
  [
    "UTM source, medium, campaign",
    "The page URL's utm_* tags, in their own fields",
  ],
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
  "Query strings, in-page anchors and referrer paths",
]

export function WhatIsStored() {
  return (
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
        <RowTable headings={["Field", "Stored as"]} rows={STORED} />
        <NeverStored />
      </div>
    </Section>
  )
}

function NeverStored() {
  return (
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
        A reverse proxy or hosting platform may log IP addresses in its own
        access logs, outside the application's control. Check or turn those off
        if you want no IP addresses anywhere.
      </p>
    </div>
  )
}
