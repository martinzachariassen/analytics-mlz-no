/**
 * Counts visits to the landing page and the public demo with a tracking script that the server
 * names (TRACKER_SCRIPT_URL, TRACKER_SITE_ID). Only the landing page for a visitor who is not
 * signed in and the demo call loadTracker; the signed-in dashboard never loads the script, so
 * every function here does nothing there.
 */

export type Tracking = { script: string; site: string }

type Props = Record<string, string>

type TrackerApi = {
  track(name: string, props?: Props): void
  pageview(url?: string): void
}

declare global {
  interface Window {
    mlz?: TrackerApi
  }
}

let requested = false
/** Calls made before the script has loaded, replayed once it has. */
let waiting: ((api: TrackerApi) => void)[] = []

/** Adds the tracking script once, with automatic page views off: callers send their own. */
export function loadTracker(tracking: Tracking) {
  if (requested) return
  requested = true
  const script = document.createElement("script")
  script.src = tracking.script
  script.dataset.site = tracking.site
  script.dataset.auto = "false"
  // The tracker ignores localhost unless told otherwise; this lets `make dev` count too.
  script.dataset.allowLocalhost = "true"
  script.addEventListener("load", flush)
  document.head.append(script)
}

function flush() {
  const api = window.mlz
  if (!api) return
  for (const call of waiting) call(api)
  waiting = []
}

function whenLoaded(call: (api: TrackerApi) => void) {
  if (!requested) return
  if (window.mlz) {
    call(window.mlz)
    return
  }
  waiting.push(call)
}

/**
 * A page view of path on this origin, if the tracker was loaded. The current query goes along so
 * that utm_* tags are counted; the tracker drops every other parameter.
 */
export function trackPageview(path: string) {
  const url = new URL(`${path}${location.search}`, location.origin).href
  whenLoaded((api) => api.pageview(url))
}

/** A custom event, if the tracker was loaded. */
export function trackEvent(name: string, props?: Props) {
  whenLoaded((api) => api.track(name, props))
}

/** Forgets the script, for tests. */
export function resetTracker() {
  requested = false
  waiting = []
  delete window.mlz
}
