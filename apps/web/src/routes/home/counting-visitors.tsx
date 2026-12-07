import type { CSSProperties } from "react"

import { Code, hangingIndent, Section } from "./shared"

type Salt = { day: string; text: string; deleted: boolean }

const DAY_MS = 24 * 60 * 60 * 1000
const DELETED_SALTS_SHOWN = 2
const UTC_WEEKDAY = new Intl.DateTimeFormat("en-GB", {
  weekday: "long",
  timeZone: "UTC",
})

// The note under the formula lines up with the hash it describes.
const FORMULA_PREFIX = "visitor_id = "

// The salts are struck out after the hash has entered, oldest first.
const FIRST_STRIKE_STEP = 2

export function CountingVisitors() {
  return (
    <Section
      tint
      eyebrow="Counting visitors"
      title={
        <>
          A visitor id that <em>forgets</em> itself every night
        </>
      }
      lede="Visitors are counted with a hash instead of a cookie. Its salt is random, replaced every UTC day and the old one deleted, so an id cannot be tied to yesterday's or to the same person on another site. The cost: someone who visits on three days counts as three visitors."
    >
      <div className="flex flex-col gap-6">
        <div data-reveal>
          <Code>
            <span
              className="block"
              style={hangingIndent(FORMULA_PREFIX.length)}
            >
              {FORMULA_PREFIX}
              <span className="text-accent-deep">SHA-256</span>
              (daily_salt, site_id, ip, user_agent)
            </span>
            <span
              className="block text-fg-muted"
              style={{ paddingLeft: `${FORMULA_PREFIX.length}ch` }}
            >
              truncated to 63 bits
            </span>
          </Code>
        </div>
        <DailySalts />
      </div>
    </Section>
  )
}

function DailySalts() {
  const salts = saltsUpTo(new Date())
  return (
    <ol
      data-reveal="group"
      className="grid gap-2 sm:grid-cols-3"
      aria-label="Daily salts"
    >
      {salts.map(({ day, text, deleted }, index) => (
        <li
          key={day}
          className={`flex flex-col gap-1 rounded-brand border p-4 text-copy ${deleted ? "bg-surface" : "border-transparent bg-tint"}`}
        >
          <span
            className={`self-start font-mono text-xs ${deleted ? "strike" : "text-accent-deep"}`}
            style={deleted ? strikeOrder(FIRST_STRIKE_STEP + index) : undefined}
          >
            salt {day}
          </span>
          <span className="text-fg-secondary">{text}</span>
        </li>
      ))}
    </ol>
  )
}

/** Today's salt and the ones deleted before it, oldest first, named after their UTC day. */
export function saltsUpTo(now: Date): Salt[] {
  const salts: Salt[] = []
  for (let daysAgo = DELETED_SALTS_SHOWN; daysAgo > 0; daysAgo--) {
    salts.push({
      day: UTC_WEEKDAY.format(now.getTime() - daysAgo * DAY_MS),
      text: "Deleted just after midnight UTC",
      deleted: true,
    })
  }
  salts.push({
    day: UTC_WEEKDAY.format(now),
    text: "In use today, random",
    deleted: false,
  })
  return salts
}

function strikeOrder(index: number): CSSProperties {
  return { "--strike": index } as CSSProperties
}
