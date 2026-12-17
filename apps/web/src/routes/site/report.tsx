import { type ReactNode, Suspense, useEffect, useState } from "react"
import { Link, useSearchParams } from "react-router"

import { BarList } from "@/components/bar-list"
import { DataTable } from "@/components/data-table"
import { IntervalSelect } from "@/components/date-range-picker"
import { ErrorNote, Unavailable } from "@/components/error-note"
import { ExportLink } from "@/components/export-link"
import { GoalButton } from "@/components/goal-button"
import { KpiStrip } from "@/components/kpi-strip"
import { loadWorldMap, WorldMap } from "@/components/lazy-world-map"
import { Panel, TextTabs } from "@/components/panel"
import { ProportionStrip } from "@/components/proportion-strip"
import { TopSeriesChart } from "@/components/top-series-chart"
import { EventSnippets } from "@/components/tracking-snippet"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { exportUrl, type FilterDim } from "@/lib/api"
import { DIMS, formatValue } from "@/lib/dims"
import { METRIC, useMetricParam } from "@/lib/metrics"
import { fetchedAt, useBreakdown, useStats } from "@/lib/queries"
import { useDebounced } from "@/lib/use-debounced"
import { MAX_FILTERS, useScope } from "@/lib/use-scope"

export type ReportConfig = {
  tabs: { dim: FilterDim; label?: string }[]
  /** Extra panel above the chart. */
  extra?: "map" | "strip"
}

export const REPORTS: Record<string, ReportConfig> = {
  pages: {
    tabs: [
      { dim: "path", label: "All pages" },
      { dim: "entry", label: "Entry pages" },
      { dim: "exit", label: "Exit pages" },
      { dim: "hostname", label: "Hostnames" },
    ],
  },
  sources: {
    tabs: [
      { dim: "referrer", label: "Referrers" },
      { dim: "utm_source", label: "UTM source" },
      { dim: "utm_medium", label: "UTM medium" },
      { dim: "utm_campaign", label: "UTM campaign" },
    ],
  },
  locations: { tabs: [{ dim: "country", label: "Countries" }], extra: "map" },
  devices: {
    tabs: [
      { dim: "device", label: "Device type" },
      { dim: "browser", label: "Browser" },
      { dim: "os", label: "Operating system" },
    ],
    extra: "strip",
  },
}

const PAGE_SIZE = 100
/** What "Load more" asks for: every row the server will return. */
const MAX_ROWS = 1000
const SEARCH_DEBOUNCE_MS = 250
const EVENT_ROWS = 200
const PROPERTY_ROWS = 50
const TOP_SERIES_IN_STRIP = 5

/**
 * The value picked in the URL if this period's rows contain it, otherwise the top row's value.
 */
function pickListed(
  picked: string | null,
  rows: { value: string }[] | undefined
): string | undefined {
  const listed = picked !== null && rows?.some((row) => row.value === picked)
  if (listed) return picked
  return rows?.[0]?.value
}

/**
 * A full report for one area: the KPIs, the top five values over time, and a
 * table with every value and all metrics. Tabs pick the dimension (?tab=).
 */
export function ReportPage({ report }: { report: keyof typeof REPORTS }) {
  const config = REPORTS[report]!
  const { siteId } = useScope()
  const [params] = useSearchParams()
  const tabParam = params.get("tab")
  const dim =
    config.tabs.find((tab) => tab.dim === tabParam)?.dim ?? config.tabs[0]!.dim
  // The table's own state (how many rows were loaded, what was typed) belongs to one site and
  // one dimension, so back, forward and a site switch start it afresh.
  return <ReportBody key={`${siteId}:${dim}`} report={report} dim={dim} />
}

function ReportBody({
  report,
  dim,
}: {
  report: keyof typeof REPORTS
  dim: FilterDim
}) {
  const config = REPORTS[report]!
  const sc = useScope()
  const [limit, setLimit] = useState(PAGE_SIZE)
  const [search, setSearch] = useState("")
  const needle = useDebounced(search.trim(), SEARCH_DEBOUNCE_MS)
  const [metric, setMetric] = useMetricParam()

  const stats = useStats(sc.siteId, sc.scope, sc.interval)
  const rows = useBreakdown(sc.siteId, sc.scope, dim, {
    limit,
    metrics: "full",
  })
  // When the server has more rows than were loaded, a search also asks the server, so values
  // past the first page are found. Not for formatted values (countries): the server only knows codes.
  const truncated = rows.data?.length === limit
  const searchable = !DIMS[dim].format && sc.filters.length < MAX_FILTERS
  const serverSearch = truncated && searchable
  const searchScope = {
    ...sc.scope,
    filters: [...sc.filters, { dim, op: "contains" as const, value: needle }],
  }
  const searching = serverSearch && needle !== ""
  const found = useBreakdown(
    sc.siteId,
    searchScope,
    dim,
    { limit: PAGE_SIZE, metrics: "full" },
    searching
  )
  const table = searching ? found : rows
  const typedAheadOfSearch = search.trim() !== needle
  // While the server search catches up with what was typed, an empty list is not final.
  const pending =
    serverSearch &&
    (typedAheadOfSearch || (searching && found.isPlaceholderData))
  const exportScope = searchable && needle !== "" ? searchScope : sc.scope

  const total = stats.data?.summary.visitors
  const setTab = (nextDim: FilterDim) => {
    setLimit(PAGE_SIZE)
    setSearch("")
    sc.updateParams((query) => query.set("tab", nextDim))
  }

  let tabs: ReactNode
  if (config.tabs.length > 1) {
    tabs = (
      <TextTabs
        label="Dimension"
        value={dim}
        onChange={setTab}
        items={config.tabs.map((tab) => ({
          value: tab.dim,
          label: tab.label ?? DIMS[tab.dim].plural,
        }))}
      />
    )
  }

  return (
    <div className="flex flex-col gap-3 lg:gap-4">
      <KpiStrip
        stats={stats.data}
        failed={stats.isError}
        metric={metric}
        onMetric={setMetric}
        now={fetchedAt(stats)}
      />
      <ErrorNote queries={[stats, rows, found]} />
      {config.extra === "map" && (
        <VisitorMapPanel
          rows={rows}
          total={total}
          onSelect={(code) => sc.openDetail({ dim: "country", value: code })}
        />
      )}
      <Panel
        title={`Top ${DIMS[dim].plural.toLowerCase()} over time`}
        description={METRIC[metric].label}
        tabs={tabs}
        action={<IntervalSelect sc={sc} />}
      >
        {config.extra === "strip" && (
          <ProportionStrip
            dim={dim}
            rows={rows.data}
            max={TOP_SERIES_IN_STRIP}
          />
        )}
        {rows.isError ? (
          <Unavailable />
        ) : (
          <TopSeriesChart
            sc={sc}
            dim={dim}
            rows={rows.data}
            metric={METRIC[metric]}
          />
        )}
      </Panel>
      <Panel
        title={DIMS[dim].plural}
        bodyClassName="p-0"
        action={
          <ExportLink
            // The file holds what the table shows, so a search narrows it too.
            href={exportUrl.breakdown(sc.siteId, exportScope, dim)}
            label={DIMS[dim].plural.toLowerCase()}
          />
        }
      >
        {table.isError ? (
          <Unavailable className="h-40" />
        ) : (
          <DataTable
            dim={dim}
            rows={table.data}
            loading={table.isPending}
            searching={pending}
            total={total}
            onOpen={(row) => sc.openDetail({ dim, value: row.value })}
            canLoadMore={!searching && truncated && limit < MAX_ROWS}
            onLoadMore={() => setLimit(MAX_ROWS)}
            search={search}
            onSearch={setSearch}
          />
        )}
      </Panel>
    </div>
  )
}

function VisitorMapPanel({
  rows,
  total,
  onSelect,
}: {
  rows: ReturnType<typeof useBreakdown>
  total?: number
  onSelect: (code: string) => void
}) {
  useEffect(() => {
    void loadWorldMap()
  }, [])
  return (
    <Panel
      title="Visitor map"
      description="Country from IP; the IP is never stored"
    >
      <Suspense fallback={<Skeleton className="aspect-2/1" />}>
        <VisitorMap rows={rows} total={total} onSelect={onSelect} />
      </Suspense>
    </Panel>
  )
}

function VisitorMap({
  rows,
  total,
  onSelect,
}: {
  rows: ReturnType<typeof useBreakdown>
  total?: number
  onSelect: (code: string) => void
}) {
  if (rows.isError) return <Unavailable className="aspect-2/1 h-auto" />
  if (!rows.data) return <Skeleton className="aspect-2/1" />
  return <WorldMap rows={rows.data} total={total} onSelect={onSelect} />
}

/** Custom events: the table of events, and for one event its properties. */
export function EventsPage() {
  const sc = useScope()
  const [metric, setMetric] = useMetricParam()
  const stats = useStats(sc.siteId, sc.scope, sc.interval)
  const events = useBreakdown(sc.siteId, sc.scope, "event", {
    limit: EVENT_ROWS,
    metrics: "full",
  })
  const total = stats.data?.summary.visitors
  const [params] = useSearchParams()
  const event = pickListed(params.get("event"), events.data)
  const setPicked = (value: string) =>
    sc.updateParams((query) => {
      query.set("event", value)
      query.delete("prop")
    })

  return (
    <div className="flex flex-col gap-3 lg:gap-4">
      <KpiStrip
        stats={stats.data}
        failed={stats.isError}
        metric={metric}
        onMetric={setMetric}
        now={fetchedAt(stats)}
      />
      <ErrorNote queries={[stats, events]} />
      <Panel
        title="Top events over time"
        description={`${METRIC[metric].label} per event`}
        action={<IntervalSelect sc={sc} />}
      >
        {events.isError ? (
          <Unavailable />
        ) : (
          <TopSeriesChart
            sc={sc}
            dim="event"
            rows={events.data}
            metric={METRIC[metric]}
          />
        )}
      </Panel>
      <div className="grid gap-3 lg:grid-cols-12 lg:gap-4">
        <Panel
          title="Events"
          description="Conversion = share of all visitors"
          className="lg:col-span-7"
          bodyClassName="p-0"
          action={
            <ExportLink
              href={exportUrl.breakdown(sc.siteId, sc.scope, "event")}
              label="events"
            />
          }
        >
          {events.isError ? (
            <Unavailable className="h-40" />
          ) : (
            <DataTable
              dim="event"
              rows={events.data}
              loading={events.isPending}
              total={total}
              onOpen={(row) =>
                sc.openDetail({ dim: "event", value: row.value })
              }
            />
          )}
        </Panel>
        {event !== undefined ? (
          <Properties
            event={event}
            events={events.data?.map((row) => row.value) ?? []}
            onEvent={setPicked}
            className="lg:col-span-5"
            total={total}
          />
        ) : (
          events.data?.length === 0 && <NoEventsPanel siteId={sc.siteId} />
        )}
      </div>
    </div>
  )
}

function NoEventsPanel({ siteId }: { siteId: string }) {
  return (
    <Panel title="No custom events yet" className="lg:col-span-5">
      <div className="flex flex-col gap-3">
        <p className="text-sm text-fg-secondary">
          Custom events count what page views can&apos;t: sign-ups, downloads,
          button clicks. They show up here within seconds.
        </p>
        <EventSnippets />
        <Link
          to={`/sites/${siteId}/settings#tracking`}
          className="self-start text-xs text-accent-deep underline"
        >
          More in the tracking settings
        </Link>
      </div>
    </Panel>
  )
}

function Properties({
  event,
  events,
  onEvent,
  className,
  total,
}: {
  event: string
  /** Every event in the period, for the picker. */
  events: string[]
  onEvent: (event: string) => void
  className?: string
  total?: number
}) {
  const sc = useScope()
  const scope = { ...sc.scope, compare: undefined }
  const keys = useBreakdown(sc.siteId, scope, "prop_key", {
    event,
    limit: PROPERTY_ROWS,
  })
  const [params] = useSearchParams()
  const key = pickListed(params.get("prop"), keys.data)
  const values = useBreakdown(
    sc.siteId,
    scope,
    "prop",
    { event, key, limit: PROPERTY_ROWS },
    key !== undefined
  )
  const hasPicker = events.length > 1
  const hasNoKeys = keys.data?.length === 0

  return (
    <Panel
      // With several events the picker names the event, so the title need not.
      title={hasPicker ? "Properties" : formatValue("event", event)}
      description={hasPicker ? undefined : "Properties"}
      className={className}
      action={
        <>
          {hasPicker && (
            <Select value={event} onValueChange={onEvent}>
              <SelectTrigger size="sm" className="w-36" aria-label="Event">
                <SelectValue />
              </SelectTrigger>
              <SelectContent align="end">
                {events.map((name) => (
                  <SelectItem key={name} value={name}>
                    {formatValue("event", name)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
          <GoalButton siteId={sc.siteId} kind="event" value={event} />
          {key !== undefined && (
            <ExportLink
              href={exportUrl.breakdown(sc.siteId, scope, "prop", {
                event,
                key,
              })}
              label={`${key} values`}
            />
          )}
          {keys.data && keys.data.length > 0 && (
            <Select
              value={key}
              onValueChange={(value) =>
                sc.updateParams((query) => query.set("prop", value))
              }
            >
              <SelectTrigger size="sm" className="w-40" aria-label="Property">
                <SelectValue placeholder="Property" />
              </SelectTrigger>
              <SelectContent align="end">
                {keys.data.map((row) => (
                  <SelectItem key={row.value} value={row.value}>
                    {row.value}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </>
      }
    >
      {keys.isError || values.isError ? (
        <ErrorNote queries={[keys, values]} />
      ) : hasNoKeys ? (
        <p className="py-10 text-center text-xs text-fg-muted">
          This event has no properties.
        </p>
      ) : (
        <BarList
          dim="prop"
          rows={values.data}
          loading={keys.isPending || values.isPending}
          total={total}
          rowsShown={PROPERTY_ROWS}
          showCount
          countLabel="Events"
        />
      )}
    </Panel>
  )
}
