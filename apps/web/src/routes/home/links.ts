export const REPO = "https://github.com/martinzachariassen/analytics-mlz-no"
export const DOCS = `${REPO}/blob/main/docs`

/** The public demo's sites, with the fixed ids `analytics seed -public` gives them. */
export const DEMO_SHOP = "/sites/coffeeroasts"
export const DEMO_BLOG = "/sites/fjordwriting"

/** A page in the demo. DEMO_URL may carry a path of its own, so the path is appended. */
export function demoLink(demoURL: string, path = ""): string {
  const base = demoURL.endsWith("/") ? demoURL.slice(0, -1) : demoURL
  return `${base}${path}`
}
