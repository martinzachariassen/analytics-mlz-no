import { ArrowRight } from "lucide-react"

import { Delta } from "@/components/delta"

import { DEMO_SHOP, demoLink } from "./links"

const VISITORS_PER_DAY = [
  42, 48, 45, 60, 55, 50, 64, 70, 66, 61, 75, 82, 78, 90,
]
const PREVIOUS_VISITORS_PER_DAY = [
  38, 40, 44, 41, 47, 45, 50, 52, 49, 55, 54, 58, 60, 62,
]
const CHART_WIDTH = 400
const CHART_HEIGHT = 120
const CHART_MAX_VALUE = 100

const KPIS = [
  {
    label: "Visitors",
    value: "2,481",
    current: 2481,
    previous: 2103,
    lowerIsBetter: false,
  },
  {
    label: "Page views",
    value: "6,904",
    current: 6904,
    previous: 6164,
    lowerIsBetter: false,
  },
  {
    label: "Bounce",
    value: "41%",
    current: 0.41,
    previous: 0.427,
    lowerIsBetter: true,
  },
]

const TOP_SOURCES = [
  { name: "google.com", barPercent: 82, visitors: "1,204" },
  { name: "instagram.com", barPercent: 54, visitors: "788" },
  { name: "facebook.com", barPercent: 31, visitors: "452" },
]

/**
 * A picture of the dashboard, so visitors know what they will get. Not real data. With a demo,
 * it is named after the demo's shop and opens that site in the demo.
 */
export function DashboardPreview({ demoURL }: { demoURL?: string }) {
  if (!demoURL) {
    return (
      <div
        aria-hidden
        className="pointer-events-none overflow-hidden rounded-brand border border-border-strong bg-surface shadow-(--shadow-pop) select-none"
      >
        <PreviewBody siteName="example.com" status="12 online" />
      </div>
    )
  }
  return (
    <a
      href={demoLink(demoURL, DEMO_SHOP)}
      data-mlz-event="demo-open"
      data-mlz-event-position="preview"
      className="group block overflow-hidden rounded-brand border border-border-strong bg-surface shadow-(--shadow-pop) transition-[border-color,translate] select-none hover:-translate-y-0.5 hover:border-accent motion-reduce:transition-none motion-reduce:hover:translate-y-0"
    >
      <span className="sr-only">
        Open the Nordlys Coffee dashboard in the live demo
      </span>
      <PreviewBody siteName="Nordlys Coffee" status="Live demo" />
      <span
        aria-hidden
        className="flex items-center justify-between border-t bg-tint px-5 py-3 text-sm font-medium text-accent-deep"
      >
        Open this dashboard
        <ArrowRight className="size-4 transition-transform group-hover:translate-x-0.5" />
      </span>
    </a>
  )
}

function PreviewBody({
  siteName,
  status,
}: {
  siteName: string
  status: string
}) {
  return (
    <div aria-hidden>
      <div className="flex items-center justify-between border-b px-5 py-4">
        <span className="display text-[26px]">{siteName}</span>
        <span className="eyebrow flex items-center gap-2 text-fg">
          <span className="size-1.5 rounded-full bg-accent-deep" />
          {status}
        </span>
      </div>
      <PreviewKpis />
      <div className="px-5 pt-5">
        <PreviewChart />
      </div>
      <PreviewSources />
    </div>
  )
}

function PreviewKpis() {
  const lastIndex = KPIS.length - 1
  return (
    <div className="grid grid-cols-3 border-b">
      {KPIS.map((kpi, index) => (
        <div
          key={kpi.label}
          className={`flex flex-col gap-2 p-4 ${index < lastIndex ? "border-r" : ""}`}
        >
          <span className="eyebrow">{kpi.label}</span>
          <span className="figure text-[26px]">{kpi.value}</span>
          <Delta
            plain
            className="self-start"
            current={kpi.current}
            previous={kpi.previous}
            lowerIsBetter={kpi.lowerIsBetter}
          />
        </div>
      ))}
    </div>
  )
}

function toPolylinePoints(values: number[]): string {
  const points = values.map((value, index) => {
    const x = (index / (values.length - 1)) * CHART_WIDTH
    const y = CHART_HEIGHT - (value / CHART_MAX_VALUE) * CHART_HEIGHT
    return `${x.toFixed(1)},${y.toFixed(1)}`
  })
  return points.join(" ")
}

function PreviewChart() {
  const currentPoints = toPolylinePoints(VISITORS_PER_DAY)
  const previousPoints = toPolylinePoints(PREVIOUS_VISITORS_PER_DAY)
  const areaPoints = `0,${CHART_HEIGHT} ${currentPoints} ${CHART_WIDTH},${CHART_HEIGHT}`

  return (
    <svg
      viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`}
      className="h-28 w-full"
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <polygon points={areaPoints} fill="var(--accent)" opacity={0.16} />
      <polyline
        points={previousPoints}
        fill="none"
        stroke="var(--fg-muted)"
        strokeWidth={1.5}
        strokeDasharray="4 4"
        vectorEffect="non-scaling-stroke"
      />
      <polyline
        points={currentPoints}
        fill="none"
        stroke="var(--accent-deep)"
        strokeWidth={2}
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  )
}

function PreviewSources() {
  return (
    <div className="flex flex-col p-5 text-[13px]">
      {TOP_SOURCES.map((source, index) => (
        <div key={source.name} className="flex h-8 items-center gap-2">
          <span className="w-6 text-[11px] text-fg-muted">0{index + 1}</span>
          <span className="relative flex h-full flex-1 items-center">
            <span
              className="absolute inset-y-1 left-0 rounded-r-sm border-l-2 border-accent-deep bg-violet/15"
              style={{ width: `${source.barPercent}%` }}
            />
            <span className="relative px-2">{source.name}</span>
          </span>
          <span className="tnum w-12 text-right">{source.visitors}</span>
        </div>
      ))}
    </div>
  )
}
