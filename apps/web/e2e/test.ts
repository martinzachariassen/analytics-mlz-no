import { test as base, expect } from "@playwright/test"

/** Every test fails if the Content-Security-Policy blocked something the page needed. */
export const test = base.extend<{ noBlockedContent: undefined }>({
  noBlockedContent: [
    async ({ page }, use) => {
      const blocked: string[] = []
      page.on("console", (message) => {
        if (/Content Security Policy/i.test(message.text()))
          blocked.push(message.text())
      })
      await use(undefined)
      expect(blocked).toEqual([])
    },
    { auto: true },
  ],
})
