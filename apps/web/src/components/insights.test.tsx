// @vitest-environment happy-dom
import { cleanup, screen, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { Insights } from "@/components/insights"
import { bucket, row, stats, summary } from "@/test/fixtures"
import { mockFetch, renderInSite } from "@/test/render"

afterEach(cleanup)

const referrers = {
  "/api/sites/abc/breakdown": [row(""), row("news.example", 40)],
}

describe("Insights", () => {
  it("says how visitors changed, the top referrer and the busiest day", async () => {
    mockFetch(referrers)
    const { container } = renderInSite(() => <Insights stats={stats()} />)
    await screen.findByText("news.example")
    expect(container.textContent).toContain("Visitors are up 25%.")
    expect(container.textContent).toContain(
      "news.example is the top referrer (40% of visitors)."
    )
    expect(container.textContent).toMatch(
      /Busiest was Monday 2 Nov with 50 visitors/
    )
  })

  it("calls a small change flat, and a drop a drop", async () => {
    mockFetch(referrers)
    const { container, unmount } = renderInSite(() => (
      <Insights stats={stats({ previous: summary({ visitors: 99 }) })} />
    ))
    await screen.findByText("news.example")
    expect(container.textContent).toContain("Visitors are flat")
    unmount()

    mockFetch(referrers)
    const view = renderInSite(() => (
      <Insights stats={stats({ previous: summary({ visitors: 200 }) })} />
    ))
    await screen.findByText("news.example")
    expect(view.container.textContent).toContain("Visitors are down 50%.")
  })

  it("leaves the change out without a comparison, and says nothing without visitors", async () => {
    mockFetch(referrers)
    const { container, unmount } = renderInSite(
      () => <Insights stats={stats()} />,
      "/sites/abc?compare=off"
    )
    await screen.findByText("news.example")
    expect(container.textContent).not.toContain("Visitors are")
    unmount()

    const calls = mockFetch(referrers)
    const empty = renderInSite(() => (
      <Insights stats={stats({ summary: summary() })} />
    ))
    // The sentences wait for the referrers, so they must have arrived before "nothing" counts.
    await waitFor(() => {
      expect(calls.some((c) => c.includes("/breakdown"))).toBe(true)
      expect(empty.client.isFetching()).toBe(0)
    })
    expect(empty.container.textContent).toBe("")
  })

  it("names the day of the busiest hour and the year of the busiest month", async () => {
    mockFetch(referrers)
    const hourly = renderInSite(() => (
      <Insights
        stats={stats({
          period: { ...stats().period, interval: "hour" },
          timeseries: [
            bucket("2026-11-02T10:00:00Z", { visitors: 5 }),
            bucket("2026-11-02T11:00:00Z", { visitors: 9 }),
          ],
        })}
      />
    ))
    await screen.findByText("news.example")
    expect(hourly.container.textContent).toMatch(
      /Busiest was Monday 2 Nov at \d\d:00 with 9 visitors/
    )
    cleanup()

    mockFetch(referrers)
    const monthly = renderInSite(() => (
      <Insights
        stats={stats({
          period: { ...stats().period, interval: "month" },
          timeseries: [
            bucket("2025-11-15T00:00:00Z", { visitors: 5 }),
            bucket("2026-11-15T00:00:00Z", { visitors: 9 }),
          ],
        })}
      />
    ))
    await screen.findByText("news.example")
    expect(monthly.container.textContent).toContain("Busiest was November 2026")
  })
})
