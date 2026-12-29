import { useQuery } from "@tanstack/react-query"
import { Link } from "react-router"

import { AddSiteDialog } from "@/components/add-site-dialog"
import { Delta } from "@/components/delta"
import { ErrorNote } from "@/components/error-note"
import { PageHeader } from "@/components/page-header"
import { Sparkline } from "@/components/sparkline"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { LiveDot } from "@/components/waiting-for-data"
import { api, type Site } from "@/lib/api"
import { formatNumber } from "@/lib/format"
import { PERIODS, type Period, periodRange } from "@/lib/period"
import { fetchedAt, pastBuckets, useDemo, useSites } from "@/lib/queries"
import { useParamChoice, useToday } from "@/lib/use-scope"
import { useTitle } from "@/lib/use-title"

/** The periods the site list offers; each row links to the dashboard with the same one. */
const LIST_PERIODS = ["today", "7d", "30d", "12m"] as const satisfies Period[]

export function SitesPage() {
  useTitle("Sites")
  const sites = useSites()
  const demo = useDemo()
  const count = sites.data?.length
  const [period, setPeriod] = useParamChoice("period", LIST_PERIODS, "7d")

  return (
    <>
      <PageHeader
        title={
          <span className="flex items-baseline gap-2">
            Sites
            {count !== undefined && (
              <span className="text-xs font-normal text-fg-muted">{count}</span>
            )}
          </span>
        }
        actions={
          <>
            <Select
              value={period}
              onValueChange={(v) =>
                setPeriod(v as (typeof LIST_PERIODS)[number])
              }
            >
              <SelectTrigger size="sm" aria-label="Period">
                <SelectValue />
              </SelectTrigger>
              <SelectContent align="end">
                {LIST_PERIODS.map((p) => (
                  <SelectItem key={p} value={p}>
                    {PERIODS[p]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {!demo && <AddSiteDialog fromUrl />}
          </>
        }
      />
      <div className="mx-auto flex w-full max-w-[1100px] flex-col gap-6 p-4 sm:p-6 lg:py-10">
        {sites.isPending && (
          <div className="flex flex-col gap-px overflow-hidden rounded-lg border bg-border">
            {[0, 1, 2].map((i) => (
              <div key={i} className="bg-surface p-5">
                <Skeleton className="h-10" />
              </div>
            ))}
          </div>
        )}
        {sites.isError && <ErrorNote queries={[sites]} />}
        {count === 0 && (
          <div className="flex flex-col items-start gap-4 rounded-lg border border-dashed px-6 py-14 sm:px-10">
            <p className="display text-2xl">No sites yet</p>
            <p className="max-w-[48ch] text-fg-secondary">
              Add your first website to get a tracking snippet. Numbers show up
              within seconds of the first visit.
            </p>
            <AddSiteDialog />
          </div>
        )}
        {sites.data && sites.data.length > 0 && (
          <div className="flex flex-col">
            <div className="eyebrow hidden grid-cols-[1fr_10rem_7rem_5rem] gap-6 px-5 pb-2 sm:grid">
              <span>Site</span>
              <span>Trend</span>
              <span className="text-right">Visitors</span>
              <span className="text-right">Change</span>
            </div>
            <ul className="flex flex-col gap-2">
              {sites.data.map((s, i) => (
                <SiteRow key={s.id} site={s} index={i} period={period} />
              ))}
            </ul>
          </div>
        )}
      </div>
    </>
  )
}

function SiteRow({
  site,
  index,
  period,
}: {
  site: Site
  index: number
  period: Period
}) {
  const today = useToday()
  const range = periodRange(period, new Date(today))
  const waiting = site.first_event_at === null
  const stats = useQuery({
    queryKey: ["stats", site.id, range],
    queryFn: () => api.stats(site.id, range),
    enabled: !waiting,
  })
  const sparkline = stats.data
    ? pastBuckets(stats.data.timeseries, fetchedAt(stats)).map(
        (b) => b.visitors
      )
    : []

  return (
    <li className="rise" style={{ "--i": index } as React.CSSProperties}>
      <Link
        to={`/sites/${site.id}${period === "7d" ? "" : `?period=${period}`}`}
        className="hover-lift grid grid-cols-[1fr_auto] items-center gap-x-6 gap-y-3 rounded-lg border bg-surface px-5 py-4 sm:grid-cols-[1fr_10rem_7rem_5rem]"
      >
        <span className="flex min-w-0 flex-col gap-1">
          <span className="truncate text-[15px] font-semibold">
            {site.name}
          </span>
          <span className="truncate text-xs text-fg-muted">{site.domain}</span>
        </span>
        <span className="max-sm:order-last max-sm:col-span-2">
          {waiting ? (
            <span className="flex items-center gap-2 text-xs text-fg-muted">
              <LiveDot />
              Waiting for first event
            </span>
          ) : stats.data ? (
            <Sparkline values={sparkline} />
          ) : stats.isError ? (
            <span
              className="text-xs text-destructive"
              title={stats.error.message}
            >
              Could not load
            </span>
          ) : (
            <Skeleton className="h-9 w-full" />
          )}
        </span>
        <span className="figure text-right text-[22px]">
          {stats.data ? (
            formatNumber(stats.data.summary.visitors)
          ) : waiting || stats.isError ? (
            <span className="text-fg-muted">–</span>
          ) : (
            <Skeleton className="ml-auto h-7 w-14" />
          )}
        </span>
        <span className="text-right max-sm:hidden">
          {stats.data && (
            <Delta
              current={stats.data.summary.visitors}
              previous={stats.data.previous.visitors}
            />
          )}
        </span>
      </Link>
    </li>
  )
}
