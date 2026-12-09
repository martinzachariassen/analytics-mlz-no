import {
  differenceInCalendarDays,
  endOfMonth,
  format,
  isSameYear,
  parseISO,
  startOfMonth,
  subDays,
  subMonths,
} from "date-fns"

import type { Interval, RangeParams } from "@/lib/api"

export const PERIODS = {
  today: "Today",
  yesterday: "Yesterday",
  "7d": "Last 7 days",
  "30d": "Last 30 days",
  month: "This month",
  last_month: "Last month",
  "12m": "Last 12 months",
} as const

export type Period = keyof typeof PERIODS

export const DEFAULT_PERIOD: Period = "7d"

export function isPeriod(v: string | null): v is Period {
  return v !== null && Object.hasOwn(PERIODS, v)
}

/** The browser's IANA time zone, so days match what the user sees on their clock. */
export const timeZone =
  Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"

const day = (d: Date) => format(d, "yyyy-MM-dd")

/** Converts a preset into the API's inclusive from/to dates in the browser's time zone. */
export function periodRange(p: Period, now = new Date()): RangeParams {
  switch (p) {
    case "today":
      return { from: day(now), to: day(now), tz: timeZone }
    case "yesterday": {
      const y = subDays(now, 1)
      return { from: day(y), to: day(y), tz: timeZone }
    }
    case "7d":
      return { from: day(subDays(now, 6)), to: day(now), tz: timeZone }
    case "30d":
      return { from: day(subDays(now, 29)), to: day(now), tz: timeZone }
    case "month":
      return { from: day(startOfMonth(now)), to: day(now), tz: timeZone }
    case "last_month": {
      const m = subMonths(now, 1)
      return {
        from: day(startOfMonth(m)),
        to: day(endOfMonth(m)),
        tz: timeZone,
      }
    }
    case "12m":
      return {
        from: day(startOfMonth(subMonths(now, 11))),
        to: day(now),
        tz: timeZone,
      }
  }
}

/** "28 Oct – 3 Nov 2026", or "Tue 3 Nov 2026" for a single day. */
export function formatRange(r: Pick<RangeParams, "from" | "to">): string {
  const from = parseISO(r.from)
  const to = parseISO(r.to)
  if (r.from === r.to) return format(from, "EEE d MMM yyyy")
  if (!isSameYear(from, to))
    return `${format(from, "d MMM yyyy")} – ${format(to, "d MMM yyyy")}`
  if (from.getMonth() === to.getMonth())
    return `${format(from, "d")}–${format(to, "d MMM yyyy")}`
  return `${format(from, "d MMM")} – ${format(to, "d MMM yyyy")}`
}

/** Number of days in a range, inclusive. */
export function rangeDays(r: Pick<RangeParams, "from" | "to">): number {
  return differenceInCalendarDays(parseISO(r.to), parseISO(r.from)) + 1
}

/** Intervals the API allows for a range, and the one it picks by default. */
export function intervalsFor(r: Pick<RangeParams, "from" | "to">): {
  allowed: Interval[]
  auto: Interval
} {
  const days = rangeDays(r)
  const allowed: Interval[] = []
  if (days <= 7) allowed.push("hour")
  if (days <= 400) allowed.push("day")
  if (days >= 14) allowed.push("week")
  if (days >= 60) allowed.push("month")
  const auto: Interval = days <= 2 ? "hour" : days <= 93 ? "day" : "month"
  return { allowed, auto }
}

export const INTERVALS: Record<Interval, string> = {
  hour: "Hourly",
  day: "Daily",
  week: "Weekly",
  month: "Monthly",
}

/** The longest range the API accepts, in days (five years). */
export const MAX_RANGE_DAYS = 1830

/** No site has data from before this year; it also keeps typo years like 0001 out of the API. */
const FIRST_YEAR = 2000

export function isDay(v: string | null): v is string {
  if (v === null || !/^\d{4}-\d{2}-\d{2}$/.test(v)) return false
  const parsed = parseISO(v)
  if (Number.isNaN(parsed.getTime())) return false
  return parsed.getFullYear() >= FIRST_YEAR
}

export { day as formatDay }
