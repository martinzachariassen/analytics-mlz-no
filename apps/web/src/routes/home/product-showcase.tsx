import { ArrowUpRight } from "lucide-react"
import { useState } from "react"

import { useTheme } from "@/components/theme-provider"

import { DEMO_SHOP, demoLink } from "./links"

type View = {
  id: string
  label: string
  caption: string
  demoPath: string
}

const OVERVIEW: View = {
  id: "overview",
  label: "Overview",
  caption:
    "Visitors, visits, page views, bounce rate and visit duration, each against the previous period.",
  demoPath: DEMO_SHOP,
}

// Must match LANDING_VIEWS in scripts/screenshots.ts, which takes the pictures.
const VIEWS: View[] = [
  OVERVIEW,
  {
    id: "sources",
    label: "Sources",
    caption:
      "Referrers, UTM campaigns and channels. Click any of them to filter the whole dashboard.",
    demoPath: `${DEMO_SHOP}/sources`,
  },
  {
    id: "events",
    label: "Events",
    caption:
      "Goals with their conversion rate, and custom events with their properties.",
    demoPath: `${DEMO_SHOP}/events`,
  },
]

// The pictures are 1280×800 at twice the pixels; the size keeps the page from shifting.
const IMAGE_WIDTH = 2560
const IMAGE_HEIGHT = 1600

/**
 * The real dashboard, as screenshots of the public demo's shop, in the page's theme. With a
 * demo, each view opens the same page there.
 */
export function ProductShowcase({ demoURL }: { demoURL?: string }) {
  const [current, setCurrent] = useState(OVERVIEW)
  const { resolvedTheme } = useTheme()
  const src = `/landing/${current.id}-${resolvedTheme}.webp`
  const alt = `The ${current.label} page of the dashboard for Nordlys Coffee, a made-up shop`

  return (
    <figure className="flex flex-col gap-4">
      <div className="overflow-hidden rounded-brand border border-border-strong bg-surface shadow-(--shadow-pop)">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b bg-surface-2 px-3 py-2">
          <fieldset className="flex gap-1">
            <legend className="sr-only">Dashboard views</legend>
            {VIEWS.map((view) => (
              <ViewButton
                key={view.id}
                view={view}
                pressed={view.id === current.id}
                onSelect={setCurrent}
              />
            ))}
          </fieldset>
          {demoURL && (
            <a
              href={demoLink(demoURL, current.demoPath)}
              data-mlz-event="demo-open"
              data-mlz-event-position="preview"
              className="link flex items-center gap-1 px-2 text-sm font-medium text-accent-deep"
            >
              Open in the live demo
              <ArrowUpRight aria-hidden className="size-4" />
            </a>
          )}
        </div>
        {/* On a phone the whole screen would be too small to read: it shows the numbers and the
            chart, without the sidebar, at twice the size. */}
        <div className="overflow-hidden max-sm:aspect-[5/4]">
          <img
            key={src}
            src={src}
            alt={alt}
            width={IMAGE_WIDTH}
            height={IMAGE_HEIGHT}
            decoding="async"
            className="block aspect-[16/10] h-auto w-full animate-in duration-(--motion-base) fade-in max-sm:w-[200%] max-sm:max-w-none max-sm:-translate-x-[20%]"
          />
        </div>
      </div>
      <figcaption className="max-w-[70ch] text-copy text-fg-secondary">
        {current.caption}
      </figcaption>
    </figure>
  )
}

function ViewButton({
  view,
  pressed,
  onSelect,
}: {
  view: View
  pressed: boolean
  onSelect: (view: View) => void
}) {
  return (
    <button
      type="button"
      aria-pressed={pressed}
      onClick={() => onSelect(view)}
      className="rounded-sm px-3 py-1.5 text-sm font-medium text-fg-secondary transition-colors duration-(--motion-fast) hover:text-fg aria-pressed:bg-surface aria-pressed:text-fg aria-pressed:shadow-[0_0_0_1px_var(--border-strong)]"
    >
      {view.label}
    </button>
  )
}
