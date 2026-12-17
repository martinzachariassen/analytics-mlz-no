// @vitest-environment happy-dom
import { act, cleanup } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { MAX_RANGE_DAYS, rangeDays } from "@/lib/period"
import {
  encodeFilter,
  MAX_FILTERS,
  parseFilter,
  type ScopeState,
  withFilter,
} from "@/lib/use-scope"
import { renderInSite } from "@/test/render"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

/** Renders useScope at url and returns a getter for the latest value. */
function scopeAt(url: string) {
  let latest: ScopeState
  const view = renderInSite((sc) => {
    latest = sc
    return <span />
  }, url)
  return { ...view, sc: () => latest }
}

describe("parseFilter", () => {
  it("parses dim:op:value and keeps colons in the value", () => {
    expect(parseFilter("path:is:/a:b")).toEqual({
      dim: "path",
      op: "is",
      value: "/a:b",
    })
  })
  it("rejects unknown operators, dimensions and malformed input", () => {
    expect(parseFilter("path:like:/a")).toBeNull()
    expect(parseFilter("nope:is:/a")).toBeNull()
    expect(parseFilter("path")).toBeNull()
  })
  it("caps the number of filters at what the API accepts", () => {
    expect(MAX_FILTERS).toBe(10)
  })
  it("round-trips with encodeFilter", () => {
    const f = { dim: "path", op: "contains", value: "blog" } as const
    expect(parseFilter(encodeFilter(f))).toEqual(f)
  })
})

describe("useScope", () => {
  it("accepts a custom range of 1830 days, the most the API allows", () => {
    const { sc } = scopeAt(
      "/sites/abc?period=custom&from=2021-10-31&to=2026-11-03"
    )
    expect(sc().period).toBe("custom")
    expect(sc().range).toMatchObject({ from: "2021-10-31", to: "2026-11-03" })
  })

  it("falls back to the default period for a custom range the API would refuse", () => {
    const { sc } = scopeAt(
      "/sites/abc?period=custom&from=2019-01-01&to=2026-11-03"
    )
    expect(sc().period).toBe("7d")
    expect(rangeDays(sc().range)).toBeLessThanOrEqual(MAX_RANGE_DAYS)
    expect(sc().range.from).not.toBe("2019-01-01")
  })

  it("falls back for a range one day past the limit", () => {
    const { sc } = scopeAt(
      "/sites/abc?period=custom&from=2021-10-30&to=2026-11-03"
    )
    expect(sc().period).toBe("7d")
  })

  it("reads period, comparison, interval, filters and the detail from the URL", () => {
    const { sc } = scopeAt(
      "/sites/abc?period=custom&from=2026-11-01&to=2026-11-03&compare=year&interval=hour&f=path:is:/a:b&f=bad&detail=referrer:news.example:8080"
    )
    expect(sc().period).toBe("custom")
    expect(sc().range).toMatchObject({ from: "2026-11-01", to: "2026-11-03" })
    expect(sc().compare).toBe("year")
    expect(sc().interval).toBe("hour")
    expect(sc().filters).toEqual([{ dim: "path", op: "is", value: "/a:b" }])
    expect(sc().detail).toEqual({ dim: "referrer", value: "news.example:8080" })
  })

  it("falls back for values it cannot use", () => {
    // A reversed range, an interval the range does not allow, an unknown dimension in detail.
    const { sc } = scopeAt(
      "/sites/abc?period=custom&from=2026-11-05&to=2026-11-01&compare=off&interval=month&detail=nope:x"
    )
    expect(sc().period).toBe("7d")
    expect(sc().interval).toBe("day")
    expect(sc().compare).toBeUndefined()
    expect(sc().detail).toBeNull()
    expect(scopeAt("/sites/abc?detail=path").sc().detail).toBeNull()
  })

  it("keeps one filter per dimension and operator, and removes filters", () => {
    const { sc, search } = scopeAt("/sites/abc?f=path:is:/a&f=path:is_not:/b")
    act(() => sc().addFilter({ dim: "path", op: "is", value: "/c" }))
    expect(search().getAll("f")).toEqual(["path:is_not:/b", "path:is:/c"])
    act(() => sc().removeFilter({ dim: "path", op: "is_not", value: "/b" }))
    expect(search().getAll("f")).toEqual(["path:is:/c"])
    act(() => sc().clearFilters())
    expect(search().getAll("f")).toEqual([])
  })

  it("adds no filter past the limit, but still replaces one", () => {
    const dims = ["path", "entry", "exit", "referrer", "utm_source"]
    const full = dims.flatMap((dim) => [`${dim}:is:/a`, `${dim}:is_not:/b`])
    expect(full).toHaveLength(MAX_FILTERS)
    const query = full.map((raw) => `f=${raw}`).join("&")
    const { sc, search } = scopeAt(`/sites/abc?${query}`)

    act(() => sc().addFilter({ dim: "path", op: "contains", value: "x" }))
    expect(search().getAll("f")).toEqual(full)

    act(() => sc().addFilter({ dim: "path", op: "is", value: "/c" }))
    expect(search().getAll("f")).toHaveLength(MAX_FILTERS)
    expect(search().getAll("f")).toContain("path:is:/c")
    expect(search().getAll("f")).not.toContain("path:is:/a")
  })

  it("keeps both of two updates made before a render", () => {
    const { sc, search } = scopeAt("/sites/abc?detail=path:/a")
    act(() => {
      const s = sc()
      s.addFilter({ dim: "path", op: "is", value: "/a" })
      s.openDetail(null)
      s.updateParams((q) => q.set("tab", "entry"))
    })
    expect(search().getAll("f")).toEqual(["path:is:/a"])
    expect(search().get("detail")).toBeNull()
    expect(search().get("tab")).toBe("entry")
  })

  it("carries the scope to other views, but not the open sheet or ?new", () => {
    const { sc } = scopeAt("/sites/abc?period=30d&detail=path:/a&new=1")
    expect(sc().search).toBe("?period=30d")
  })

  it("resets the interval and custom dates when a preset is picked", () => {
    const { sc, search } = scopeAt(
      "/sites/abc?period=custom&from=2026-11-01&to=2026-11-02&interval=hour"
    )
    act(() => sc().setPeriod("30d"))
    expect(search().toString()).toBe("period=30d")
  })

  it("moves a preset on at midnight in a tab left open", () => {
    vi.useFakeTimers({
      now: new Date(2026, 10, 18, 23, 59, 0),
      shouldAdvanceTime: false,
    })
    const { sc } = scopeAt("/sites/abc?period=today")
    expect(sc().range).toMatchObject({ from: "2026-11-18", to: "2026-11-18" })
    act(() => vi.advanceTimersByTime(2 * 60_000))
    expect(sc().range).toMatchObject({ from: "2026-11-19", to: "2026-11-19" })
  })
})

describe("withFilter", () => {
  const is = (value: string) => ({ dim: "path", op: "is", value }) as const
  const isNot = (value: string) =>
    ({ dim: "path", op: "is_not", value }) as const

  it("lets a new 'is' replace the old one for the same dimension", () => {
    expect(withFilter([is("/a")], is("/b"))).toEqual([is("/b")])
  })

  it("adds up 'is not' filters, once per value", () => {
    const both = withFilter([isNot("/a")], isNot("/b"))
    expect(both).toEqual([isNot("/a"), isNot("/b")])
    expect(withFilter(both ?? [], isNot("/a"))).toEqual([
      isNot("/b"),
      isNot("/a"),
    ])
  })

  it("refuses an extra filter past the limit", () => {
    const full = Array.from({ length: MAX_FILTERS }, (_, i) => isNot(`/${i}`))
    expect(withFilter(full, isNot("/extra"))).toBeNull()
    expect(withFilter(full, isNot("/0"))).not.toBeNull()
  })
})

describe("useScope filters in the URL", () => {
  it("reads the same filter twice as one", () => {
    const view = scopeAt("/sites/abc?f=path:is_not:/a&f=path:is_not:/a")
    expect(view.sc().filters).toEqual([
      { dim: "path", op: "is_not", value: "/a" },
    ])
  })

  it("adds no history entry for a change that changes nothing", () => {
    const view = scopeAt("/sites/abc?f=path:is_not:/a")
    act(() => view.sc().addFilter({ dim: "path", op: "is_not", value: "/a" }))
    expect(view.router.state.historyAction).toBe("POP")
  })
})
