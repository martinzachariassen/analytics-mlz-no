import { hashKey, type QueryKey, useQuery } from "@tanstack/react-query"

import {
  api,
  type Bucket,
  type Dimension,
  type Interval,
  type Scope,
  type Site,
} from "@/lib/api"

export function useMe() {
  return useQuery({ queryKey: ["me"], queryFn: api.me })
}

/** Sign-in providers, the public URL and the tracker settings. Same for everyone, so cached. */
export function useAuthConfig() {
  return useQuery({ queryKey: ["auth-config"], queryFn: api.authConfig })
}

/** True on the public demo, which hides every control that would change something. */
export function useDemo() {
  return useMe().data?.demo === true
}

/** How often the realtime numbers refresh. */
export const REALTIME_POLL_MS = 10_000
/** How often the sidebar's live-visitor count refreshes when the Realtime page is not open. */
const REALTIME_COUNT_POLL_MS = 15_000

/**
 * Live visitors, shared by the sidebar badge and the Realtime page so one poll serves both.
 * `detail` adds the per-minute series and the top lists, which only the Realtime page shows.
 */
export function useRealtime(siteId: string, detail = false) {
  return useQuery({
    queryKey: ["realtime", siteId, detail ? "detail" : "count"],
    queryFn: () => api.realtime(siteId, detail),
    refetchInterval: detail ? REALTIME_POLL_MS : REALTIME_COUNT_POLL_MS,
  })
}

/** How often a site waiting for its first event is re-fetched right after it was added. */
export const WAITING_POLL_MS = 5_000
/** The interval for a site that has waited longer than FAST_POLL_FOR_MS, and for "live" views. */
export const IDLE_POLL_MS = 60_000
const FAST_POLL_FOR_MS = 60 * 60_000

/**
 * How often to re-fetch a site so onboarding moves on by itself when its first event is stored.
 * It slows down after an hour so a site that was never installed does not keep every tab busy.
 */
export function waitingPoll(site: Site, now = Date.now()): number | false {
  if (site.first_event_at !== null) return false
  const waitedMs = now - Date.parse(site.created_at)
  if (waitedMs < FAST_POLL_FOR_MS) return WAITING_POLL_MS
  return IDLE_POLL_MS
}

/**
 * One site, polled while it waits for its first event. `live` keeps polling once it has
 * data, for views that show when the last event arrived.
 */
export function useSite(siteId: string, { live = false } = {}) {
  return useQuery({
    queryKey: ["site", siteId],
    queryFn: () => api.site(siteId),
    refetchInterval: (query) => {
      const site = query.state.data
      if (!site) return false
      return waitingPoll(site) || (live ? IDLE_POLL_MS : false)
    },
  })
}

/** All sites, polled at the pace of the most recently added site that is still waiting. */
export function useSites() {
  return useQuery({
    queryKey: ["sites"],
    queryFn: api.sites,
    refetchInterval: (query) => {
      const polls = (query.state.data ?? [])
        .map((site) => waitingPoll(site))
        .filter((ms) => ms !== false)
      if (polls.length === 0) return false
      return Math.min(...polls)
    },
  })
}

/**
 * Like keepPreviousData, but only while `view` (the key without the scope) stays the same: a new
 * site, tab or event starts empty, so old rows never appear, clickable, under a new heading.
 */
export function keepPreviousFor(view: QueryKey) {
  const id = hashKey(view)
  return {
    meta: { view: id },
    placeholderData: <T>(
      previous: T | undefined,
      previousQuery: { meta?: Record<string, unknown> } | undefined
    ): T | undefined =>
      previousQuery?.meta?.view === id ? previous : undefined,
  }
}

/**
 * When a query's data was fetched, the "now" that charts cut future buckets at. Placeholder data
 * reports 0, which would hide every bucket until the new response arrives, so it counts as now.
 */
export function fetchedAt(query: { dataUpdatedAt: number }): number {
  if (query.dataUpdatedAt === 0) return Date.now()
  return query.dataUpdatedAt
}

/** The buckets that have begun by `now`. A period that includes today has empty ones after it. */
export function pastBuckets(timeseries: Bucket[], now: number): Bucket[] {
  return timeseries.filter((bucket) => new Date(bucket.t).getTime() <= now)
}

export function useGoals(siteId: string) {
  return useQuery({
    queryKey: ["goals", siteId],
    queryFn: () => api.goals(siteId),
  })
}

/** Conversions per goal. Shares the "goals" key prefix, so changing goals refetches it. */
export function useGoalStats(siteId: string, scope: Scope, enabled = true) {
  return useQuery({
    queryKey: ["goals", siteId, "stats", scope],
    queryFn: () => api.goalStats(siteId, scope),
    ...keepPreviousFor([siteId]),
    enabled,
  })
}

/** The stats request for one scope; `useStats` and the top-series chart both build on it. */
export function statsQuery(siteId: string, scope: Scope, interval?: Interval) {
  return {
    queryKey: ["stats", siteId, scope, interval],
    queryFn: () => api.stats(siteId, scope, { interval }),
  }
}

export function useStats(
  siteId: string,
  scope: Scope,
  interval?: Interval,
  enabled = true
) {
  return useQuery({
    ...statsQuery(siteId, scope, interval),
    ...keepPreviousFor([siteId]),
    enabled,
  })
}

/** Traffic by weekday and hour. The comparison does not apply, so it is not part of the key. */
export function useHeatmap(siteId: string, scope: Scope) {
  return useQuery({
    queryKey: ["heatmap", siteId, { ...scope, compare: undefined }],
    queryFn: () => api.heatmap(siteId, scope),
  })
}

export type BreakdownOpts = {
  limit?: number
  event?: string
  key?: string
  metrics?: "full"
}

/** A longer list (a new limit) of the same rows keeps the shorter one on screen meanwhile. */
const breakdownView = (siteId: string, dim: Dimension, opts: BreakdownOpts) => [
  siteId,
  dim,
  opts.event ?? "",
  opts.key ?? "",
  opts.metrics ?? "",
]

export function useBreakdown(
  siteId: string,
  scope: Scope,
  dim: Dimension,
  opts: BreakdownOpts = {},
  enabled = true
) {
  return useQuery({
    queryKey: ["breakdown", siteId, scope, dim, opts],
    queryFn: () => api.breakdown(siteId, scope, dim, opts),
    ...keepPreviousFor(breakdownView(siteId, dim, opts)),
    enabled,
  })
}
