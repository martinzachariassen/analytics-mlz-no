import { CalendarOff, Link2Off, Scale } from "lucide-react"

import { type Card, Cards, Code, Section } from "./shared"

const SALTS = [
  { day: "Tuesday", text: "Deleted just after midnight UTC", deleted: true },
  { day: "Wednesday", text: "Deleted just after midnight UTC", deleted: true },
  { day: "Thursday", text: "In use today, random", deleted: false },
]

const COUNTING: Card[] = [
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
        <DailySalts />
        <Cards items={COUNTING} />
      </div>
    </Section>
  )
}

function DailySalts() {
  return (
    <ol className="grid gap-2 sm:grid-cols-3" aria-label="Daily salts">
      {SALTS.map(({ day, text, deleted }) => (
        <li
          key={day}
          className={`flex flex-col gap-1 rounded-brand border p-4 text-sm ${deleted ? "bg-surface" : "border-transparent bg-tint"}`}
        >
          <span
            className={`font-mono text-xs ${deleted ? "text-fg-muted line-through" : "text-accent-deep"}`}
          >
            salt {day}
          </span>
          <span className="text-fg-secondary">{text}</span>
        </li>
      ))}
    </ol>
  )
}
