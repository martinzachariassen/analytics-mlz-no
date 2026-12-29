// @vitest-environment happy-dom
import { cleanup, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it } from "vitest"

import { DetailSheet } from "@/components/detail-sheet"
import type { Stats } from "@/lib/api"
import { mockFetch, renderInSite } from "@/test/render"

const summary = {
  pageviews: 120,
  visitors: 42,
  visits: 50,
  bounce_rate: 0.4,
  avg_duration: 65,
}
const stats: Stats = {
  period: { from: "2026-11-05", to: "2026-11-11", tz: "UTC", interval: "day" },
  summary,
  previous: { ...summary, visitors: 21 },
  timeseries: [],
}

afterEach(cleanup)
let calls: string[]
beforeEach(() => {
  calls = mockFetch({
    "/api/sites/abc/stats": stats,
    "/api/sites/abc/breakdown": [{ value: "NO", visitors: 30, pageviews: 80 }],
  })
})

describe("DetailSheet", () => {
  it("stays closed without ?detail", () => {
    renderInSite(() => <DetailSheet />)
    expect(screen.queryByRole("dialog")).toBeNull()
  })

  it("shows the value's numbers, scoped to it", async () => {
    renderInSite(() => <DetailSheet />, "/sites/abc?detail=path:/blog")

    const dialog = await screen.findByRole("dialog")
    expect(dialog.textContent).toContain("/blog")
    expect(await screen.findByText("42")).toBeTruthy()
    expect(
      calls.some(
        (c) => c.includes("stats") && c.includes("f=path%3Ais%3A%2Fblog")
      )
    ).toBe(true)
  })

  it("measures the share against the dashboard without the filter it replaces", async () => {
    renderInSite(
      () => <DetailSheet />,
      "/sites/abc?f=path:is:/other&f=country:is:NO&detail=path:/blog"
    )
    await screen.findByText("42")
    const statsCalls = calls.filter((c) => c.includes("/stats"))
    expect(statsCalls.length).toBeGreaterThan(0)
    expect(statsCalls.some((c) => c.includes("%2Fother"))).toBe(false)
    expect(statsCalls.every((c) => c.includes("country%3Ais%3ANO"))).toBe(true)
  })

  it("shows the change only with a comparison", async () => {
    const { unmount } = renderInSite(
      () => <DetailSheet />,
      "/sites/abc?compare=off&detail=path:/blog"
    )
    await screen.findByText("42")
    expect(screen.queryByText("+100%")).toBeNull()
    unmount()

    mockFetch({
      "/api/sites/abc/stats": { ...stats, compare: stats.period },
      "/api/sites/abc/breakdown": [],
    })
    renderInSite(() => <DetailSheet />, "/sites/abc?detail=path:/blog")
    expect(await screen.findByText("+100%")).toBeTruthy()
  })

  it("stops waiting when the request failed", async () => {
    mockFetch({ "/api/sites/abc/breakdown": [] })
    renderInSite(() => <DetailSheet />, "/sites/abc?detail=path:/blog")
    const dialog = await screen.findByRole("dialog")
    expect(await screen.findByText("Not available")).toBeTruthy()
    await waitFor(() =>
      expect(dialog.querySelector('[data-slot="skeleton"]')).toBeNull()
    )
  })

  it("turns the value into a dashboard filter and closes", async () => {
    const user = userEvent.setup()
    const { search } = renderInSite(
      () => <DetailSheet />,
      "/sites/abc?detail=path:/blog"
    )
    await user.click(
      await screen.findByRole("button", { name: /Filter dashboard by this/ })
    )
    await waitFor(() => expect(search().get("detail")).toBeNull())
    expect(search().getAll("f")).toEqual(["path:is:/blog"])
  })

  it("cannot add an eleventh filter", async () => {
    const dims = ["path", "entry", "exit", "referrer", "utm_source"]
    const query = dims
      .flatMap((dim) => [`f=${dim}:is_not:/a`, `f=${dim}:contains:b`])
      .join("&")
    renderInSite(() => <DetailSheet />, `/sites/abc?${query}&detail=path:/blog`)
    const button = await screen.findByRole("button", {
      name: /At most 10 filters/,
    })
    expect(button).toHaveProperty("disabled", true)
  })

  it("opens the view on its own period when it has one", async () => {
    renderInSite(
      () => <DetailSheet period="today" />,
      "/sites/abc?period=12m&interval=month&detail=path:/blog"
    )
    const link = await screen.findByRole("link", { name: /Open Pages/ })
    expect(link.getAttribute("href")).toBe(
      "/sites/abc/pages?period=today&tab=path"
    )
    expect(
      calls.some((c) => c.includes("stats") && c.includes("interval=hour"))
    ).toBe(true)
  })

  it("on Realtime, leaves out the filters the page does not show", async () => {
    renderInSite(
      () => <DetailSheet period="today" />,
      "/sites/abc?f=country:is:NO&detail=path:/blog"
    )
    await screen.findByText("42")
    const statsCalls = calls.filter((c) => c.includes("/stats"))
    expect(statsCalls.length).toBeGreaterThan(0)
    expect(statsCalls.some((c) => c.includes("country"))).toBe(false)
    const link = screen.getByRole("link", { name: /Open Pages/ })
    expect(link.getAttribute("href")).toBe(
      "/sites/abc/pages?period=today&tab=path"
    )
  })

  it("on Realtime, opens the overview filtered by the value alone", async () => {
    renderInSite(
      () => <DetailSheet period="today" />,
      "/sites/abc?f=country:is:NO&detail=path:/blog"
    )
    const link = await screen.findByRole("link", {
      name: /Filter dashboard by this/,
    })
    const href = new URL(link.getAttribute("href")!, "http://x")
    expect(href.pathname).toBe("/sites/abc")
    expect(href.searchParams.get("period")).toBe("today")
    expect(href.searchParams.getAll("f")).toEqual(["path:is:/blog"])
  })
})
