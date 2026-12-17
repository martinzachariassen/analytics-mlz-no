import AxeBuilder from "@axe-core/playwright"
import { expect, type Page } from "@playwright/test"

import { test } from "./test.ts"

/** Fails on serious and critical WCAG 2.2 AA violations on the current page. */
async function expectAccessible(page: Page) {
  const { violations } = await new AxeBuilder({ page })
    .withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"])
    .analyze()
  const blocking = violations.filter(
    (v) => v.impact === "serious" || v.impact === "critical"
  )
  expect(
    blocking.map(
      (v) =>
        `${v.id}: ${v.help}\n${v.nodes.map((n) => `    ${n.target.join(" ")} — ${n.failureSummary?.split("\n").slice(1).join(" ")}`).join("\n")}`
    )
  ).toEqual([])
}

/** A browser user agent, since the server drops bots silently. */
const BROWSER_USER_AGENT =
  "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

const SCROLL_PAUSE_MS = 100
const PHONE = { width: 390, height: 844 }

/** Runs in the page: scrolls down most of a screen at a time until the bottom. */
async function scrollToBottom(pauseMs: number) {
  while (window.scrollY + window.innerHeight < document.body.scrollHeight) {
    window.scrollBy({ top: window.innerHeight * 0.8, behavior: "instant" })
    await new Promise((resolve) => setTimeout(resolve, pauseMs))
  }
}

/** Serves / with the landing page on, as the server does with LANDING_PAGE=1. */
async function turnOnLandingPage(page: Page, path = "/") {
  await page.route(path, async (route) => {
    const response = await route.fetch()
    const html = await response.text()
    const off = '<meta name="landing-page" content="off" />'
    expect(html).toContain(off)
    await route.fulfill({
      response,
      body: html.replace(off, off.replace("off", "on")),
    })
  })
}

/** Opens a demo site's overview from the site list; returns its base path. */
async function openSite(page: Page, name: string) {
  await page.goto("/sites")
  await page.getByRole("link", { name: new RegExp(name) }).click()
  await expect(page).toHaveURL(/\/sites\/[^/?]+(\?.*)?$/)
  return new URL(page.url()).pathname
}

test.describe("signed out", () => {
  test.use({ storageState: { cookies: [], origins: [] } })

  test("pages carry production's Content-Security-Policy", async ({ page }) => {
    const response = await page.goto("/")
    expect(response?.headers()["content-security-policy"]).toContain(
      "script-src 'self' 'sha256-"
    )
  })

  test("the sign-in page is accessible and not indexed", async ({ page }) => {
    await page.goto("/")
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible()
    await expect(
      page.getByRole("link", { name: "Open demo dashboard" })
    ).toBeVisible()
    await expect(page.locator('meta[name="robots"]')).toHaveAttribute(
      "content",
      /noindex/
    )
    await expectAccessible(page)
  })

  test("/login is the sign-in page, also with the landing page", async ({
    page,
  }) => {
    await turnOnLandingPage(page, "/login")
    await page.goto("/login")
    await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible()
    await expect(page).toHaveURL(/\/login$/)
    await expectAccessible(page)
  })

  test("the landing page offers sign-in and is accessible", async ({
    page,
  }) => {
    await turnOnLandingPage(page)
    await page.goto("/")
    await expect(
      page.getByRole("link", { name: "Open demo dashboard" })
    ).toBeVisible()
    await expectAccessible(page)
  })

  test("the landing page switches theme and stays accessible", async ({
    page,
  }) => {
    await turnOnLandingPage(page)
    await page.goto("/")
    const html = page.locator("html")
    const before = await html.getAttribute("data-theme")
    await page
      .getByRole("button", { name: /Switch to (light|dark) mode/ })
      .click()
    await expect(html).not.toHaveAttribute("data-theme", before ?? "")
    await expectAccessible(page)
  })

  test.describe("with motion", () => {
    test.use({ contextOptions: { reducedMotion: "no-preference" } })

    test("the landing page reveals every section on the way down", async ({
      page,
    }) => {
      await turnOnLandingPage(page)
      await page.goto("/")
      const revealable = page.locator("[data-reveal]")
      await expect(revealable.first()).toBeAttached()
      // Scrolls a screen at a time, as a reader would. scrollIntoViewIfNeeded waits for each
      // element to stop moving, which an entrance animation during a smooth scroll can delay.
      await page.evaluate(scrollToBottom, SCROLL_PAUSE_MS)
      for (const element of await revealable.all()) {
        await expect(element).toHaveAttribute("data-revealed")
      }
    })

    test.describe("on a phone", () => {
      test.use({ viewport: PHONE })

      test("the menu takes the reader to the section", async ({ page }) => {
        await turnOnLandingPage(page)
        await page.goto("/")
        await page.getByRole("button", { name: "Open menu" }).click()
        await page
          .getByRole("navigation", { name: "Sections" })
          .getByRole("link", { name: "FAQ" })
          .click()
        await expect(page).toHaveURL(/#faq$/)
        await expect(
          page.getByRole("heading", { name: "Questions people ask first" })
        ).toBeInViewport()
      })
    })
  })

  test("the dashboard sends signed-out visitors home", async ({ page }) => {
    await page.goto("/sites")
    await expect(page).toHaveURL(/\/$/)
  })
})

test("the site list shows the demo sites", async ({ page }) => {
  await page.goto("/sites")
  await expect(
    page.getByRole("link", { name: /Fjord Labs Blog/ })
  ).toBeVisible()
  await expect(
    page.getByRole("link", { name: /Fjord Labs Docs/ })
  ).toBeVisible()
  await expectAccessible(page)
})

test("overview shows numbers and survives a filter round trip", async ({
  page,
}) => {
  await openSite(page, "Fjord Labs Blog")
  await expect(page.getByText("Visitors").first()).toBeVisible()
  await expectAccessible(page)

  await page.getByRole("button", { name: "Filter", exact: true }).click()
  await page.getByRole("option", { name: "Device" }).click()
  await page.getByRole("option").first().click()
  await expect(page).toHaveURL(/[?&]f=device%3Ais%3A/)

  await page.getByLabel("Remove filter").click()
  await expect(page).not.toHaveURL(/[?&]f=/)
})

test("a report row opens the detail sheet, which can filter the dashboard", async ({
  page,
}) => {
  const base = await openSite(page, "Fjord Labs Blog")
  await page.goto(`${base}/pages`)
  await expect(page.getByRole("row").nth(1)).toBeVisible()
  await expectAccessible(page)

  await page.getByRole("row").nth(1).getByRole("button").first().click()
  const sheet = page.getByRole("dialog")
  await expect(sheet).toBeVisible()
  await expectAccessible(page)

  await sheet.getByRole("button", { name: "Filter dashboard by this" }).click()
  await expect(sheet).toBeHidden()
  await expect(page).toHaveURL(/[?&]f=path%3Ais%3A/)
  await expect(page).not.toHaveURL(/[?&]detail=/)
})

for (const view of ["realtime", "sources", "locations", "devices", "events"]) {
  test(`the ${view} view renders and is accessible`, async ({ page }) => {
    const errors: string[] = []
    page.on("pageerror", (e) => errors.push(e.message))
    const base = await openSite(page, "Fjord Labs Docs")
    await page.goto(`${base}/${view}`)
    await expect(page.locator("main")).toBeVisible()
    await page.waitForLoadState("networkidle")
    await expect(page.getByRole("alert")).toHaveCount(0)
    await expectAccessible(page)
    expect(errors).toEqual([])
  })
}

test("settings shows the tracking code", async ({ page }) => {
  const base = await openSite(page, "Fjord Labs Docs")
  await page.goto(`${base}/settings`)
  await expect(page.getByRole("navigation", { name: "Settings" })).toBeVisible()
  await expect(page.getByText("Tracking code").first()).toBeVisible()
  await expect(page.locator("pre").first()).toContainText("data-site")
  await expectAccessible(page)
})

test("the overview shows conversions for the seeded goals", async ({
  page,
}) => {
  await openSite(page, "Fjord Labs Blog")
  const goals = page.getByTitle("Filter by this goal").filter({
    hasText: "newsletter-signup",
  })
  await expect(goals).toBeVisible()
  await expect(goals).toContainText("%")
  await expectAccessible(page)

  await goals.click()
  await expect(page).toHaveURL(/[?&]f=event%3Ais%3Anewsletter-signup/)
})

test("goals can be added and removed in settings", async ({ page }) => {
  const base = await openSite(page, "Fjord Labs Docs")
  await page.goto(`${base}/settings#goals`)
  await page.getByRole("combobox", { name: "Goal type" }).click()
  await page.getByRole("option", { name: "Page" }).click()
  await page.getByLabel("Add a goal").fill("/docs/e2e-goal")
  await page.getByRole("button", { name: "Add", exact: true }).click()
  const remove = page.getByRole("button", {
    name: "Remove goal /docs/e2e-goal",
  })
  await expect(remove).toBeVisible()
  await expectAccessible(page)

  await remove.click()
  await expect(remove).toHaveCount(0)
})

test("a report table exports the filtered rows as CSV", async ({ page }) => {
  const base = await openSite(page, "Fjord Labs Blog")
  await page.goto(`${base}/pages?f=device%3Ais%3Adesktop`)
  const download = page.waitForEvent("download")
  await page.getByRole("link", { name: "Export pages as CSV" }).click()
  const file = await download
  expect(file.suggestedFilename()).toMatch(
    /^localhost-path-\d{4}-\d{2}-\d{2}-\d{4}-\d{2}-\d{2}\.csv$/
  )
  const stream = await file.createReadStream()
  let csv = ""
  for await (const chunk of stream) csv += chunk
  const [header, first] = csv.split("\n")
  expect(header).toBe(
    "\uFEFFpath,visitors,pageviews,visits,bounce_rate,avg_duration_seconds,previous_visitors"
  )
  expect(first).toMatch(/^\/[^,]*,\d+,\d+,\d+,\d\.\d{4},\d+\.\d,\d+$/)
})

test("a failed panel says so and recovers with Try again", async ({ page }) => {
  let fail = true
  await page.route("**/api/sites/*/heatmap*", (route) =>
    fail
      ? route.fulfill({
          status: 500,
          contentType: "application/json",
          body: JSON.stringify({ error: "database is locked" }),
        })
      : route.fallback()
  )
  await openSite(page, "Fjord Labs Docs")
  const alert = page.getByRole("alert")
  // The query retries 5xx twice with backoff before giving up.
  await expect(alert).toContainText("database is locked", { timeout: 15_000 })
  await expect(alert).toHaveCount(1)
  await expectAccessible(page)

  fail = false
  await page.getByRole("button", { name: "Try again" }).click()
  await expect(alert).toHaveCount(0)
  await expect(page.getByText("Active hours")).toBeVisible()
  await expectAccessible(page)
})

test("a new site waits for its first event, then moves on by itself", async ({
  page,
}, testInfo) => {
  // One site per project and run: the projects share the database, and `seed -reset`
  // keeps sites added by an earlier run.
  const domain = `onboarding-${testInfo.project.name}-${Date.now()}.example`
  await page.goto("/sites")
  await page.getByRole("button", { name: "Add site" }).first().click()
  await page.getByLabel("Domain").fill(domain)
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Add site" })
    .click()

  // Adding a site lands on its overview, which waits for the first event.
  await expect(page).toHaveURL(/\/sites\/[^/]+\?new=1$/)
  const status = page.getByRole("status").filter({ hasText: "Waiting" })
  await expect(status).toContainText("Site added. Waiting for the first event")
  await expect(
    page.getByRole("heading", { name: `Install ${domain}` })
  ).toBeVisible()
  await expectAccessible(page)
  const siteId = new URL(page.url()).pathname.split("/")[2]!

  // What the tracking script sends, straight to the API server (the preview proxy may
  // rewrite headers). A browser user agent, since bots are dropped silently.
  const res = await page.request.post("http://localhost:18080/api/event", {
    headers: {
      "Content-Type": "text/plain",
      Origin: `https://${domain}`,
      "User-Agent":
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    },
    data: JSON.stringify({ site: siteId, url: `https://${domain}/` }),
  })
  expect(res.status()).toBe(202)

  // The overview polls the site every 5 seconds and swaps in the dashboard.
  await expect(status).toBeHidden({ timeout: 15_000 })
  await expect(page.getByText("Visitors").first()).toBeVisible()
  await expect(page).not.toHaveURL(/[?&]new=/)
})

test("settings waits for the first event and shows when it arrived", async ({
  page,
}, testInfo) => {
  const domain = `first-event-${testInfo.project.name}-${Date.now()}.example`
  await page.goto("/sites")
  await page.getByRole("button", { name: "Add site" }).first().click()
  await page.getByLabel("Domain").fill(domain)
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Add site" })
    .click()
  await expect(page).toHaveURL(/\/sites\/[^/]+\?new=1$/)
  const siteId = new URL(page.url()).pathname.split("/")[2]!
  await page.goto(`/sites/${siteId}/settings`)
  const status = page.getByRole("status").filter({ hasText: "Waiting" })
  await expect(status).toBeVisible()
  await expectAccessible(page)

  const res = await page.request.post("http://localhost:18080/api/event", {
    headers: {
      "Content-Type": "text/plain",
      Origin: `https://${domain}`,
      "User-Agent":
        "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    },
    data: JSON.stringify({ site: siteId, url: `https://${domain}/` }),
  })
  expect(res.status()).toBe(202)
  // Settings polls the site while it waits and shows when the first event arrived.
  await expect(status).toBeHidden({ timeout: 15_000 })
  await expect(page.getByText(/^Last event/)).toBeVisible()
})

/** A site of its own for a test that changes it: the projects share one database. */
async function addSite(page: Page, prefix: string, project: string) {
  const domain = `${prefix}-${project}-${Date.now()}.example`
  await page.goto("/sites")
  await page.getByRole("button", { name: "Add site" }).first().click()
  await page.getByLabel("Domain").fill(domain)
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Add site" })
    .click()
  await expect(page).toHaveURL(/\/sites\/[^/]+\?new=1$/)
  return { domain, id: new URL(page.url()).pathname.split("/")[2]! }
}

test("the period, comparison and interval controls change the view", async ({
  page,
}) => {
  await openSite(page, "Fjord Labs Blog")

  await page.getByRole("button", { name: "Last 7 days", exact: true }).click()
  await page.getByRole("button", { name: /^Last 30 days/ }).click()
  await expect(page).toHaveURL(/[?&]period=30d/)

  // Picked in the calendar: the 1st to the 3rd of last month. Early in a month, this month's 3rd
  // is still in the future and cannot be picked.
  await page.getByRole("button", { name: "Last 30 days", exact: true }).click()
  const calendar = page.getByRole("dialog")
  await calendar.getByRole("button", { name: /previous month/i }).click()
  const days = calendar.getByRole("gridcell").getByRole("button")
  await days.filter({ hasText: /^1$/ }).first().click()
  await days.filter({ hasText: /^3$/ }).first().click()
  await calendar.getByRole("button", { name: "Apply" }).click()
  await expect(page).toHaveURL(
    /[?&]period=custom&from=\d{4}-\d{2}-01&to=\d{4}-\d{2}-03/
  )

  // The comparison picker is there on phones too.
  await page.getByRole("combobox", { name: "Compare with" }).click()
  await page.getByRole("option", { name: "Year over year" }).click()
  await expect(page).toHaveURL(/[?&]compare=year/)

  await page.goto(`${new URL(page.url()).pathname}?period=30d`)
  await page.getByRole("combobox", { name: "Interval" }).first().click()
  await page.getByRole("option", { name: "Weekly" }).click()
  await expect(page).toHaveURL(/[?&]interval=week/)
  await expect(page.getByText("Visitors").first()).toBeVisible()
  await expectAccessible(page)
})

test("the overview groups its reports and keeps card tabs in the URL", async ({
  page,
}) => {
  await openSite(page, "Fjord Labs Blog")
  for (const name of [
    "Content and acquisition",
    "Conversions",
    "Audience",
    "Technology and time",
  ])
    await expect(page.getByRole("region", { name })).toBeVisible()

  await page.getByRole("tab", { name: "Entry" }).click()
  await expect(page).toHaveURL(/[?&]pages_tab=entry/)
  await page.reload()
  await expect(page.getByRole("tab", { name: "Entry" })).toHaveAttribute(
    "aria-selected",
    "true"
  )
})

test("the main chart exports its time series as CSV", async ({ page }) => {
  await openSite(page, "Fjord Labs Blog")
  const download = page.waitForEvent("download")
  await page
    .getByRole("link", { name: "Export the time series as CSV" })
    .click()
  const file = await download
  let csv = ""
  for await (const chunk of await file.createReadStream()) csv += chunk
  const [header, first] = csv.split("\n")
  // The default period compares with the one before it.
  expect(header).toBe(
    "\uFEFFstart,pageviews,visitors,visits,bounce_rate,avg_duration_seconds,previous_start,previous_pageviews,previous_visitors,previous_visits,previous_bounce_rate,previous_avg_duration_seconds"
  )
  expect(first).toMatch(/^\d{4}-\d{2}-\d{2}T/)
})

test("a site can be renamed and deleted", async ({ page }, testInfo) => {
  const { domain, id } = await addSite(page, "settings", testInfo.project.name)
  await page.goto(`/sites/${id}/settings#general`)

  await page.getByLabel("Name").fill(`Renamed ${testInfo.project.name}`)
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText("Site updated")).toBeVisible()
  await page.reload()
  await expect(page.getByLabel("Name")).toHaveValue(
    `Renamed ${testInfo.project.name}`
  )

  await page.getByRole("button", { name: "Delete site" }).click()
  const confirm = page.getByRole("alertdialog")
  await expect(confirm).toContainText(
    `Delete Renamed ${testInfo.project.name}?`
  )
  await expectAccessible(page)
  await confirm.getByRole("button", { name: "Delete" }).click()
  await expect(page).toHaveURL(/\/sites$/)
  await expect(page.getByText(domain)).toHaveCount(0)
  const gone = await page.request.get(`/api/sites/${id}`)
  expect(gone.status()).toBe(404)
})

test("keyboard: shortcut help, ⌘K and theme", async ({ page }) => {
  await openSite(page, "Fjord Labs Blog")
  await expect(page.getByText("Visitors").first()).toBeVisible()

  await page.keyboard.press("?")
  const help = page.getByRole("dialog", { name: "Keyboard shortcuts" })
  await expect(help).toContainText("Toggle the comparison")
  await expectAccessible(page)
  await page.keyboard.press("Escape")

  await page.keyboard.press("ControlOrMeta+k")
  await page.getByPlaceholder("Go to a view, site or period…").fill("year over")
  await page.getByRole("option", { name: "Compare year over year" }).click()
  await expect(page).toHaveURL(/[?&]compare=year/)
  await expect(page.getByRole("dialog")).toHaveCount(0)

  const theme = await page.locator("html").getAttribute("data-theme")
  await page.keyboard.press("d")
  await expect(page.locator("html")).not.toHaveAttribute("data-theme", theme!)
})

test("the user menu switches the theme", async ({ page, isMobile }) => {
  await openSite(page, "Fjord Labs Blog")
  if (isMobile)
    await page.getByRole("button", { name: "Toggle Sidebar" }).first().click()
  const theme = await page.locator("html").getAttribute("data-theme")
  await page.getByRole("button", { name: /Local demo/ }).click()
  await page
    .getByRole("menuitem", {
      name: theme === "dark" ? /Light mode/ : /Dark mode/,
    })
    .click()
  await expect(page.locator("html")).toHaveAttribute(
    "data-theme",
    theme === "dark" ? "light" : "dark"
  )
})

test.describe("own session", () => {
  // Signing out revokes the session, so this test must not share the stored one.
  test.use({ storageState: { cookies: [], origins: [] } })

  test("signing out ends the session", async ({ page, isMobile }) => {
    await page.goto("/")
    await page.getByRole("link", { name: "Open demo dashboard" }).click()
    await expect(page).toHaveURL(/\/sites$/)
    if (isMobile)
      await page.getByRole("button", { name: "Toggle Sidebar" }).first().click()
    await page.getByRole("button", { name: /Local demo/ }).click()
    await page.getByRole("menuitem", { name: "Sign out" }).click()
    await expect(page).toHaveURL(/\/$/)
    expect((await page.request.get("/api/auth/me")).status()).toBe(401)
    await page.goto("/sites")
    await expect(page).toHaveURL(/\/$/)
  })
})

test("the real tracking script records a page view and an event", async ({
  page,
}, testInfo) => {
  // The tracker stays quiet in automated browsers and headless user agents, which is right
  // for real sites; here it has to run.
  await page.addInitScript(() =>
    Object.defineProperty(Navigator.prototype, "webdriver", {
      get: () => false,
    })
  )
  const sites = await (await page.request.get("/api/sites")).json()
  const blog = sites.find((s: { domain: string }) => s.domain === "localhost")
  const path = `/e2e-tracker-${testInfo.project.name}-${Date.now()}`
  const event = `e2e-click-${testInfo.project.name}`
  // A page "on" the blog's domain (localhost), served by the test itself on the API server's
  // origin: Chrome blocks a page it did not load from a loopback address from reaching one.
  const origin = "http://localhost:18080"
  await page.route(`${origin}${path}`, (route) =>
    route.fulfill({
      contentType: "text/html",
      body: `<!doctype html><html><head><title>Tracker test</title>
<script defer src="${origin}/api/script.js" data-site="${blog.id}" data-allow-localhost="true"></script>
</head><body><button data-mlz-event="${event}" data-mlz-event-plan="pro">Sign up</button></body></html>`,
    })
  )
  const sent = page.waitForResponse(
    (r) => r.url() === `${origin}/api/event` && r.request().method() === "POST"
  )
  await page.goto(`${origin}${path}`)
  expect((await sent).status()).toBe(202)

  const today = new Date().toISOString().slice(0, 10)
  // Realtime lists only the top 10 pages, which the seeded traffic already fills.
  await expect
    .poll(
      async () => {
        const rows = await (
          await page.request.get(
            `/api/sites/${blog.id}/breakdown?dim=path&from=${today}&to=${today}&tz=UTC&limit=100`
          )
        ).json()
        return rows.map((r: { value: string }) => r.value)
      },
      { timeout: 15_000 }
    )
    .toContain(path)

  const clicked = page.waitForResponse(
    (r) => r.url() === `${origin}/api/event` && r.request().method() === "POST"
  )
  await page.getByRole("button", { name: "Sign up" }).click()
  expect((await clicked).status()).toBe(202)
  await expect
    .poll(
      async () => {
        const rows = await (
          await page.request.get(
            `/api/sites/${blog.id}/breakdown?dim=event&from=${today}&to=${today}&tz=UTC&limit=100`
          )
        ).json()
        return rows.map((r: { value: string }) => r.value)
      },
      { timeout: 15_000 }
    )
    .toContain(event)
})

test.describe("open menus, dialogs and edge states are accessible", () => {
  test("the command menu", async ({ page }) => {
    test.fail(
      true,
      "cmdk puts a separator inside the listbox: aria-required-children; remove when fixed in theme 3"
    )
    await openSite(page, "Fjord Labs Blog")
    await page.keyboard.press("ControlOrMeta+k")
    await expect(
      page.getByPlaceholder("Go to a view, site or period…")
    ).toBeVisible()
    await expectAccessible(page)
  })

  test("the date picker", async ({ page }) => {
    test.fail(
      true,
      "the day buttons: label-content-name-mismatch; remove when fixed in theme 3"
    )
    await openSite(page, "Fjord Labs Blog")
    await page.getByRole("button", { name: "Last 7 days", exact: true }).click()
    await expect(
      page.getByRole("button", { name: /^Last 30 days/ })
    ).toBeVisible()
    await expectAccessible(page)

    await page.getByRole("button", { name: /^Last 30 days/ }).click()
    await page
      .getByRole("button", { name: "Last 30 days", exact: true })
      .click()
    await expect(page.getByRole("grid")).toBeVisible()
    await expectAccessible(page)
  })

  test("the filter popover, on a dimension and on its values", async ({
    page,
  }) => {
    test.fail(
      true,
      "the count badges are under 24 px: target-size; remove when fixed in theme 3"
    )
    await openSite(page, "Fjord Labs Blog")
    await page.getByRole("button", { name: "Filter", exact: true }).click()
    await expect(page.getByPlaceholder("Filter by…")).toBeVisible()
    await expectAccessible(page)

    await page.getByRole("option", { name: "Device" }).click()
    await expect(page.getByRole("option").first()).toBeVisible()
    await expectAccessible(page)
  })

  test("an open select", async ({ page }) => {
    test.fail(
      true,
      "the sidebar is aria-hidden but focusable behind an open select: aria-hidden-focus; remove when fixed in theme 3"
    )
    await openSite(page, "Fjord Labs Blog")
    await page.getByRole("combobox", { name: "Compare with" }).click()
    await expect(page.getByRole("listbox")).toBeVisible()
    await expectAccessible(page)
  })

  test("the user menu", async ({ page, isMobile }) => {
    test.fail(
      !isMobile,
      "the sidebar is aria-hidden but focusable behind the open menu: aria-hidden-focus; remove when fixed in theme 3"
    )
    await openSite(page, "Fjord Labs Blog")
    if (isMobile)
      await page.getByRole("button", { name: "Toggle Sidebar" }).first().click()
    await page.getByRole("button", { name: /Local demo/ }).click()
    await expect(page.getByRole("menu")).toBeVisible()
    await expectAccessible(page)
  })

  test("the add-site dialog", async ({ page }) => {
    await page.goto("/sites")
    await page.getByRole("button", { name: "Add site" }).first().click()
    await expect(
      page.getByRole("dialog", { name: "Add a website" })
    ).toBeVisible()
    await expectAccessible(page)
  })

  test("the delete-events form and its confirmation", async ({
    page,
  }, testInfo) => {
    const { id } = await addSite(page, "purge", testInfo.project.name)
    await page.goto(`/sites/${id}/settings#events`)
    await expect(page.locator("#purge-from")).toBeVisible()
    await expectAccessible(page)

    await page.locator("#purge-from").fill("2026-01-01T10:00")
    await page.locator("#purge-to").fill("2026-01-01T11:00")
    await page.getByRole("button", { name: "Delete events" }).click()
    await expect(page.getByRole("alertdialog")).toBeVisible()
    await expectAccessible(page)
  })

  test("the delete-events form with a wrong window", async ({
    page,
  }, testInfo) => {
    const { id } = await addSite(page, "purge-bad", testInfo.project.name)
    await page.goto(`/sites/${id}/settings#events`)
    await page.locator("#purge-from").fill("2026-01-01T11:00")
    await page.locator("#purge-to").fill("2026-01-01T10:00")
    await page.getByRole("button", { name: "Delete events" }).click()
    await expect(
      page.getByText("The end must be after the start.")
    ).toBeVisible()
    await expectAccessible(page)
  })

  test("the error page", async ({ page }) => {
    // A reload a moment ago makes the page show its buttons instead of reloading again.
    await page.addInitScript(() =>
      sessionStorage.setItem("mlz_chunk_reload", String(Date.now()))
    )
    await page.route("**/assets/overview-*.js", (route) => route.abort())
    await page.goto("/sites")
    await page.getByRole("link", { name: /Fjord Labs Blog/ }).click()
    await expect(page.getByText("Something went wrong")).toBeVisible()
    await expectAccessible(page)
  })

  test("a site that does not exist", async ({ page }) => {
    await page.goto("/sites/no-such-site")
    await expect(
      page.getByRole("heading", { name: "No such site" })
    ).toBeVisible()
    await expectAccessible(page)
  })

  test("an empty site list", async ({ page }) => {
    await page.route("**/api/sites", (route) =>
      route.request().method() === "GET"
        ? route.fulfill({ json: [] })
        : route.fallback()
    )
    await page.goto("/sites")
    await expect(page.getByText("No sites yet")).toBeVisible()
    await expectAccessible(page)
  })

  test("a failed site list", async ({ page }) => {
    await page.route("**/api/sites", (route) =>
      route.request().method() === "GET"
        ? route.fulfill({ status: 400, json: { error: "bad request" } })
        : route.fallback()
    )
    await page.goto("/sites")
    await expect(page.getByRole("alert")).toContainText("bad request")
    await expectAccessible(page)
  })

  test("a site with page views and no custom events", async ({
    page,
  }, testInfo) => {
    const { domain, id } = await addSite(
      page,
      "no-events",
      testInfo.project.name
    )
    const res = await page.request.post("http://localhost:18080/api/event", {
      headers: {
        "Content-Type": "text/plain",
        Origin: `https://${domain}`,
        "User-Agent": BROWSER_USER_AGENT,
      },
      data: JSON.stringify({ site: id, url: `https://${domain}/` }),
    })
    expect(res.status()).toBe(202)
    await page.goto(`/sites/${id}/events`)
    await expect(page.getByText("No custom events yet")).toBeVisible()
    await expectAccessible(page)
  })
})

test.describe("signed out, phone menu", () => {
  test.use({
    storageState: { cookies: [], origins: [] },
    viewport: PHONE,
  })

  test("the open landing page menu is accessible", async ({ page }) => {
    await turnOnLandingPage(page)
    await page.goto("/")
    await page.getByRole("button", { name: "Open menu" }).click()
    await expect(
      page.getByRole("navigation", { name: "Sections" })
    ).toBeVisible()
    await expectAccessible(page)
  })
})
