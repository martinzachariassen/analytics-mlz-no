import { useCallback, useEffect, useMemo, useSyncExternalStore } from "react"
import { useLocation, useParams, useSearchParams } from "react-router"
import { toast } from "sonner"

import type { Compare, Filter, FilterOp, Interval, Scope } from "@/lib/api"
import { isFilterDim } from "@/lib/dims"
import {
  DEFAULT_PERIOD,
  intervalsFor,
  isDay,
  isPeriod,
  MAX_RANGE_DAYS,
  type Period,
  periodRange,
  rangeDays,
  timeZone,
} from "@/lib/period"
import { trackEvent } from "@/lib/tracking"

const OPS: FilterOp[] = ["is", "is_not", "contains"]

/** The API accepts at most this many filters; extra ones in the URL are ignored. */
export const MAX_FILTERS = 10

/** Parses "dim:op:value"; the value may contain colons. */
export function parseFilter(raw: string): Filter | null {
  const dimEnd = raw.indexOf(":")
  const opEnd = raw.indexOf(":", dimEnd + 1)
  if (dimEnd < 0 || opEnd < 0) return null
  const dim = raw.slice(0, dimEnd)
  const op = raw.slice(dimEnd + 1, opEnd) as FilterOp
  if (!isFilterDim(dim) || !OPS.includes(op)) return null
  return { dim, op, value: raw.slice(opEnd + 1) }
}

export const encodeFilter = (filter: Filter) =>
  `${filter.dim}:${filter.op}:${filter.value}`

/**
 * The filters with one more. An "is" filter replaces the one for the same dimension, since a
 * visitor cannot be in two places at once. "is not" and "contains" add up, so several values can be
 * excluded. The same filter twice is added once; past MAX_FILTERS it returns null, since the extra
 * one would be ignored.
 */
export function withFilter(filters: Filter[], filter: Filter): Filter[] | null {
  const others = filters.filter((existing) => {
    if (existing.dim !== filter.dim || existing.op !== filter.op) return true
    if (filter.op === "is") return false
    return existing.value !== filter.value
  })
  if (others.length >= MAX_FILTERS) return null
  return [...others, filter]
}

export type Detail = { dim: Filter["dim"]; value: string }

/** "dim:value", parsed as an "is" filter so the dimension is checked the same way. */
function parseDetail(raw: string | null): Detail | null {
  if (!raw) return null
  const dimEnd = raw.indexOf(":")
  const filter = parseFilter(
    `${raw.slice(0, dimEnd)}:is:${raw.slice(dimEnd + 1)}`
  )
  if (!filter) return null
  return { dim: filter.dim, value: filter.value }
}

/** Fires a little after midnight, so the new date is certain to have begun. */
const PAST_MIDNIGHT_MS = 1000

function msUntilMidnight(): number {
  const now = new Date()
  const midnight = new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate() + 1
  )
  return midnight.getTime() - now.getTime()
}

// Presets such as "Today" must move on at midnight in a tab left open. Visibility is checked too,
// since timers in a sleeping laptop or a background tab can fire late.
const dayKey = () => new Date().toDateString()
function subscribeToday(changed: () => void) {
  let timer: ReturnType<typeof setTimeout>
  const schedule = () => {
    timer = setTimeout(() => {
      changed()
      schedule()
    }, msUntilMidnight() + PAST_MIDNIGHT_MS)
  }
  schedule()
  document.addEventListener("visibilitychange", changed)
  return () => {
    clearTimeout(timer)
    document.removeEventListener("visibilitychange", changed)
  }
}
/** The local date, which re-renders its users when it changes. */
export const useToday = () => useSyncExternalStore(subscribeToday, dayKey)

// React Router hands every update the params of the last render, so two updates before the next
// render (add a filter and close the sheet) would overwrite each other. The latest unrendered
// params are shared, keyed by location: once a navigation lands, the rendered params win again.
let pending: { key: string; params: URLSearchParams } | null = null

/**
 * Dashboard state that lives in the URL, shared by every view of a site:
 * period (preset or custom from/to), comparison, chart interval, filters and
 * the open detail sheet.
 */
export function useScope() {
  const { id = "" } = useParams()
  const [params, setParams] = useSearchParams()
  const today = useToday()

  const state = useMemo(() => {
    const { period, range } = readPeriod(params, today)
    const compare = readCompare(params.get("compare"))

    const { allowed, auto } = intervalsFor(range)
    const requested = params.get("interval") as Interval | null
    const interval: Interval =
      requested && allowed.includes(requested) ? requested : auto

    const filters = [...new Set(params.getAll("f"))]
      .map(parseFilter)
      .filter((filter): filter is Filter => filter !== null)
      .slice(0, MAX_FILTERS)

    const detail = parseDetail(params.get("detail"))

    const scope: Scope = { ...range, filters, compare }
    return {
      period,
      range,
      compare,
      interval,
      intervals: allowed,
      filters,
      detail,
      scope,
    }
  }, [params, today])

  const { key } = useLocation()
  useEffect(() => {
    if (pending && pending.key !== key) pending = null
  }, [key])
  const update = useCallback(
    (edit: (query: URLSearchParams) => void) => {
      const current = pending?.key === key ? pending.params : params
      const next = new URLSearchParams(current)
      edit(next)
      if (next.toString() === current.toString()) return
      pending = { key, params: next }
      setParams(next, { preventScrollReset: true })
    },
    [key, params, setParams]
  )

  const actions = useMemo(
    () => ({
      setPeriod: (period: Period) => {
        trackEvent("demo-period", { period })
        update((query) => {
          query.set("period", period)
          query.delete("from")
          query.delete("to")
          query.delete("interval")
        })
      },
      setCustom: (from: string, to: string) => {
        trackEvent("demo-period", { period: "custom" })
        update((query) => {
          query.set("period", "custom")
          query.set("from", from)
          query.set("to", to)
          query.delete("interval")
        })
      },
      setCompare: (compare: Compare | undefined) =>
        update((query) => {
          if (compare === "previous") query.delete("compare")
          else query.set("compare", compare ?? "off")
        }),
      setInterval: (interval: Interval) =>
        update((query) => query.set("interval", interval)),
      addFilter: (filter: Filter) => {
        trackEvent("demo-filter", { dim: filter.dim })
        update((query) => {
          const current = query
            .getAll("f")
            .map(parseFilter)
            .filter((existing): existing is Filter => existing !== null)
          const next = withFilter(current, filter)
          if (!next) {
            toast.error(`At most ${MAX_FILTERS} filters at a time`)
            return
          }
          query.delete("f")
          for (const each of next) query.append("f", encodeFilter(each))
        })
      },
      removeFilter: (filter: Filter) =>
        update((query) => {
          const keep = query
            .getAll("f")
            .filter((raw) => raw !== encodeFilter(filter))
          query.delete("f")
          for (const raw of keep) query.append("f", raw)
        }),
      clearFilters: () => update((query) => query.delete("f")),
      /** For view-specific parameters (tab, metric, event); keeps quick updates together. */
      updateParams: update,
      openDetail: (detail: Detail | null) =>
        update((query) => {
          if (detail) query.set("detail", `${detail.dim}:${detail.value}`)
          else query.delete("detail")
        }),
    }),
    [update]
  )

  /** The query string to carry over when moving between views. */
  const search = useMemo(() => {
    const query = new URLSearchParams(params)
    query.delete("detail")
    query.delete("new")
    const text = query.toString()
    return text ? `?${text}` : ""
  }, [params])

  return { siteId: id, ...state, ...actions, search }
}

export type ScopeState = ReturnType<typeof useScope>

/**
 * A custom from/to range when it is valid and no longer than the API allows, otherwise the
 * preset (or the default one).
 */
function readPeriod(params: URLSearchParams, today: string) {
  const requested = params.get("period")
  const from = params.get("from")
  const to = params.get("to")
  const custom =
    requested === "custom" &&
    isDay(from) &&
    isDay(to) &&
    from <= to &&
    rangeDays({ from, to }) <= MAX_RANGE_DAYS
  if (custom) {
    const period: Period | "custom" = "custom"
    return { period, range: { from, to, tz: timeZone } }
  }
  const period: Period | "custom" = isPeriod(requested)
    ? requested
    : DEFAULT_PERIOD
  return { period, range: periodRange(period, new Date(today)) }
}

/** The comparison is on (against the previous period) unless the URL says otherwise. */
function readCompare(raw: string | null): Compare | undefined {
  if (raw === "off") return undefined
  if (raw === "year") return "year"
  return "previous"
}

export const PICK_RANGE = "mlz:pick-range"

/**
 * Opens the period picker on its calendar from elsewhere (the command menu). An event rather
 * than an import, so the menu does not pull the calendar into the first download.
 */
export const openRangePicker = () => window.dispatchEvent(new Event(PICK_RANGE))

let rangePickers = 0
const rangePickerListeners = new Set<() => void>()
function subscribeRangePickers(changed: () => void) {
  rangePickerListeners.add(changed)
  return () => {
    rangePickerListeners.delete(changed)
  }
}
function countRangePicker(delta: number) {
  rangePickers += delta
  for (const listener of rangePickerListeners) listener()
}

/** Called by the period picker, so the command menu only offers a range it can open. */
export function useRangePickerMounted() {
  useEffect(() => {
    countRangePicker(1)
    return () => countRangePicker(-1)
  }, [])
}

/** Whether a period picker is on screen to answer openRangePicker. */
export const useHasRangePicker = () =>
  useSyncExternalStore(subscribeRangePickers, () => rangePickers > 0)

/** Filters, tabs and the picked event belong to one site's data; the period and comparison do not. */
const SITE_INDEPENDENT_PARAMS = ["period", "from", "to", "interval", "compare"]

export function periodSearch(search: string): string {
  const all = new URLSearchParams(search)
  const kept = new URLSearchParams()
  for (const [name, value] of all) {
    if (SITE_INDEPENDENT_PARAMS.includes(name)) kept.append(name, value)
  }
  const text = kept.toString()
  return text ? `?${text}` : ""
}

export function withParam(search: string, key: string, value: string): string {
  const q = new URLSearchParams(search)
  q.set(key, value)
  return `?${q.toString()}`
}

export const withTab = (search: string, dim: string) =>
  withParam(search, "tab", dim)

/**
 * A view parameter that must be one of `allowed`; the default (the first one unless given)
 * is left out of the URL.
 */
export function useParamChoice<T extends string>(
  key: string,
  allowed: readonly T[],
  fallback: T = allowed[0]!
): [T, (v: T) => void] {
  const [params] = useSearchParams()
  const { updateParams } = useScope()
  const raw = params.get(key)
  const value = allowed.find((choice) => choice === raw) ?? fallback
  const set = useCallback(
    (next: T) =>
      updateParams((query) => {
        if (next === fallback) query.delete(key)
        else query.set(key, next)
      }),
    [updateParams, key, fallback]
  )
  return [value, set]
}
