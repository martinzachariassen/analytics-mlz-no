import { describe, expect, it } from "vitest"

import { saltsUpTo } from "./counting-visitors"

describe("saltsUpTo", () => {
  it("names today's salt and the two deleted before it after their UTC days", () => {
    const salts = saltsUpTo(new Date("2026-12-06T12:00:00Z"))
    expect(salts.map((salt) => [salt.day, salt.deleted])).toEqual([
      ["Friday", true],
      ["Saturday", true],
      ["Sunday", false],
    ])
  })

  it("follows UTC, not the browser's time zone", () => {
    // 00:30 in Oslo on Monday is still Sunday in UTC.
    const salts = saltsUpTo(new Date("2026-12-06T23:30:00Z"))
    expect(salts.at(-1)?.day).toBe("Sunday")
  })
})
