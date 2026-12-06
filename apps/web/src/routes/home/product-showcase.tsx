import { ArrowUpRight } from "lucide-react"
import { useRef, useState } from "react"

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

type Size = "wide" | "tablet" | "phone"

const THEMES = ["light", "dark"] as const

// The pictures are 1280×800, 720×540 for tablets and 400×500 for phones, at twice the pixels
// (LANDING_SIZES in scripts/screenshots.ts); the sizes keep the page from shifting.
const WIDE_WIDTH = 2560
const WIDE_HEIGHT = 1600
const TABLET_WIDTH = 1440
const TABLET_HEIGHT = 1080
const PHONE_WIDTH = 800
const PHONE_HEIGHT = 1000
// Tailwind's sm and lg breakpoints: below them the wide picture would be too small to read.
const PHONE_QUERY = "(width < 40rem)"
const TABLET_QUERY = "(width < 64rem)"
// Browsers without requestIdleCallback (Safari) wait this long instead.
const IDLE_FALLBACK_MS = 300

/**
 * The real dashboard, as screenshots of the public demo's shop, in the page's theme. With a
 * demo, each view opens the same page there.
 */
export function ProductShowcase({ demoURL }: { demoURL?: string }) {
  const [current, setCurrent] = useState(OVERVIEW)
  const { resolvedTheme } = useTheme()
  const preloaded = useRef(false)
  const alt = `The ${current.label} page of the dashboard for Nordlys Coffee, a made-up shop`

  // Once the first picture is in, the others load in the background, so switching the view or
  // the theme never shows an empty frame.
  const preloadOthers = () => {
    if (preloaded.current) return
    preloaded.current = true
    whenIdle(preloadAllPictures)
  }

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
        <picture key={`${current.id}-${resolvedTheme}`}>
          <source
            media={PHONE_QUERY}
            srcSet={pictureURL(current.id, resolvedTheme, "phone")}
            width={PHONE_WIDTH}
            height={PHONE_HEIGHT}
          />
          <source
            media={TABLET_QUERY}
            srcSet={pictureURL(current.id, resolvedTheme, "tablet")}
            width={TABLET_WIDTH}
            height={TABLET_HEIGHT}
          />
          <img
            src={pictureURL(current.id, resolvedTheme, "wide")}
            alt={alt}
            width={WIDE_WIDTH}
            height={WIDE_HEIGHT}
            decoding="async"
            onLoad={preloadOthers}
            className="block h-auto w-full animate-in duration-(--motion-base) fade-in"
          />
        </picture>
      </div>
      <figcaption className="max-w-[70ch] text-copy text-fg-secondary">
        {current.caption}
      </figcaption>
    </figure>
  )
}

function pictureURL(viewId: string, theme: string, size: Size): string {
  const suffix = size === "wide" ? "" : `-${size}`
  return `/landing/${viewId}-${theme}${suffix}.webp`
}

/** The size the <source> media queries pick on this screen. */
function sizeForScreen(): Size {
  if (window.matchMedia(PHONE_QUERY).matches) return "phone"
  if (window.matchMedia(TABLET_QUERY).matches) return "tablet"
  return "wide"
}

/** Loads every view in both themes, at the size this screen shows, into the browser's cache. */
function preloadAllPictures() {
  const size = sizeForScreen()
  for (const view of VIEWS) {
    for (const theme of THEMES) {
      const image = new Image()
      image.src = pictureURL(view.id, theme, size)
    }
  }
}

function whenIdle(task: () => void) {
  if (typeof window.requestIdleCallback === "function") {
    window.requestIdleCallback(task)
    return
  }
  window.setTimeout(task, IDLE_FALLBACK_MS)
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
