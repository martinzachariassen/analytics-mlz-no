import { describe, expect, it } from "vitest"

import type { Bucket, PeriodInfo } from "@/lib/api"
import { METRIC } from "@/lib/metrics"
import { stats } from "@/test/fixtures"
import { bucketEnds, chartPoints } from "./traffic-chart"

const bucket = (t: string): Bucket => ({
  t,
  pageviews: 0,
  visitors: 0,
  visits: 0,
  bounce_rate: 0,
  avg_duration: 0,
})
const period = (
  from: string,
  to: string,
  interval: PeriodInfo["interval"]
): PeriodInfo => ({
  from,
  to,
  tz: "Europe/Oslo",
  interval,
})

describe("bucketEnds", () => {
  it("ends each month where the next one starts, and the last at the period's end", () => {
    const ends = bucketEnds({
      period: period("2026-10-01", "2026-11-30", "month"),
      timeseries: [
        bucket("2026-10-01T00:00:00+02:00"),
        bucket("2026-11-01T00:00:00+01:00"),
      ],
    })
    expect(ends).toEqual([
      Date.parse("2026-11-01T00:00:00+01:00"),
      Date.parse("2026-12-01T00:00:00+01:00"),
    ])
  })

  it("does not reach into the next month for a 30-day month", () => {
    // Viewed on 1 October, September is finished: 31 days from its start would say it is not.
    const [end] = bucketEnds({
      period: period("2026-09-01", "2026-09-30", "month"),
      timeseries: [bucket("2026-09-01T00:00:00+02:00")],
    })
    expect(end).toBe(Date.parse("2026-10-01T00:00:00+02:00"))
    expect(Date.parse("2026-10-01T10:00:00+02:00") < end!).toBe(false)
  })

  it("follows a 23-hour DST day and UTC periods", () => {
    const ends = bucketEnds({
      period: period("2026-03-29", "2026-03-30", "day"),
      timeseries: [
        bucket("2026-03-29T00:00:00+01:00"),
        bucket("2026-03-30T00:00:00+02:00"),
      ],
    })
    expect(ends[0]! - Date.parse("2026-03-29T00:00:00+01:00")).toBe(
      23 * 3_600_000
    )
    expect(ends[1]).toBe(Date.parse("2026-03-31T00:00:00+02:00"))

    const utc = bucketEnds({
      period: { ...period("2026-11-18", "2026-11-18", "hour"), tz: "UTC" },
      timeseries: [
        bucket("2026-11-18T22:00:00Z"),
        bucket("2026-11-18T23:00:00Z"),
      ],
    })
    expect(utc).toEqual([
      Date.parse("2026-11-18T23:00:00Z"),
      Date.parse("2026-11-19T00:00:00Z"),
    ])
  })
})

describe("chartPoints", () => {
  const day = (date: string, pageviews: number): Bucket => ({
    ...bucket(`${date}T00:00:00+01:00`),
    pageviews,
  })
  const daily = (buckets: Bucket[]) =>
    stats({
      period: period("2026-11-01", "2026-11-03", "day"),
      timeseries: buckets,
    })
  const pageviews = METRIC.pageviews

  it("leaves future buckets empty and gives the unfinished one a dashed tail", () => {
    const series = daily([
      day("2026-11-01", 5),
      day("2026-11-02", 7),
      day("2026-11-03", 9),
    ])
    const now = Date.parse("2026-11-02T12:00:00+01:00")

    const { points, partialTime } = chartPoints(series, pageviews, now)

    expect(points.map((p) => p.value)).toEqual([5, 7, null])
    expect(points.map((p) => p.current)).toEqual([5, null, null])
    expect(points.map((p) => p.tail)).toEqual([5, 7, undefined])
    expect(partialTime).toBe(Date.parse("2026-11-02T00:00:00+01:00"))
  })

  it("has no tail when every bucket is finished", () => {
    const series = daily([day("2026-11-01", 5), day("2026-11-02", 7)])
    const now = Date.parse("2026-11-09T12:00:00+01:00")

    const { points, partialTime } = chartPoints(series, pageviews, now)

    expect(points.map((p) => p.current)).toEqual([5, 7])
    expect(points.some((p) => p.tail !== undefined)).toBe(false)
    expect(partialTime).toBeUndefined()
  })

  it("draws a lone unfinished bucket as a dot, not a tail", () => {
    const series = daily([day("2026-11-01", 5)])
    const now = Date.parse("2026-11-01T12:00:00+01:00")

    const { points, partialTime } = chartPoints(series, pageviews, now)

    expect(points[0]!.current).toBe(5)
    expect(partialTime).toBeUndefined()
  })

  it("lines the comparison period up bucket by bucket", () => {
    const compared = {
      ...daily([day("2026-11-01", 5), day("2026-11-02", 7)]),
      previous_timeseries: [day("2026-10-30", 2), day("2026-10-31", 3)],
    }
    const now = Date.parse("2026-11-09T12:00:00+01:00")

    const { points } = chartPoints(compared, pageviews, now)

    expect(points.map((p) => p.previous)).toEqual([2, 3])
    expect(points[0]!.prevTime).toBe(Date.parse("2026-10-30T00:00:00+01:00"))
  })
})
