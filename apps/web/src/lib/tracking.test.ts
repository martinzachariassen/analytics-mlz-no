// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest"

import {
  loadTracker,
  resetTracker,
  trackEvent,
  trackPageview,
} from "@/lib/tracking"

const tracking = { script: "https://t.example.com/api/script.js", site: "abc" }

afterEach(() => {
  resetTracker()
  history.replaceState(null, "", "/")
  for (const script of document.querySelectorAll("script")) script.remove()
})

describe("tracking", () => {
  it("does nothing until the tracker is loaded", () => {
    const api = { track: vi.fn(), pageview: vi.fn() }
    window.mlz = api
    trackPageview("/")
    trackEvent("demo-period")
    expect(api.pageview).not.toHaveBeenCalled()
    expect(api.track).not.toHaveBeenCalled()
  })

  it("adds the script once, without automatic page views", () => {
    loadTracker(tracking)
    loadTracker(tracking)
    const scripts = document.querySelectorAll("script")
    expect(scripts).toHaveLength(1)
    expect(scripts[0]?.src).toBe(tracking.script)
    expect(scripts[0]?.dataset.site).toBe("abc")
    expect(scripts[0]?.dataset.auto).toBe("false")
  })

  it("sends what was asked for before the script loaded", () => {
    loadTracker(tracking)
    trackPageview("/sites/coffeeroasts/pages")
    trackEvent("demo-filter", { dim: "path" })

    const api = { track: vi.fn(), pageview: vi.fn() }
    window.mlz = api
    document.querySelector("script")?.dispatchEvent(new Event("load"))

    expect(api.pageview).toHaveBeenCalledWith(
      `${location.origin}/sites/coffeeroasts/pages`
    )
    expect(api.track).toHaveBeenCalledWith("demo-filter", { dim: "path" })
  })

  it("keeps the query, so the tracker can count utm_* tags", () => {
    history.replaceState(null, "", "/?utm_source=hn")
    loadTracker(tracking)
    const api = { track: vi.fn(), pageview: vi.fn() }
    window.mlz = api
    document.querySelector("script")?.dispatchEvent(new Event("load"))

    trackPageview("/")

    expect(api.pageview).toHaveBeenCalledWith(
      `${location.origin}/?utm_source=hn`
    )
  })
})
