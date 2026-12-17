/// <reference lib="dom" />

// Takes the README screenshots and the landing page's pictures of the public demo from freshly
// seeded servers:
//
//   cd apps/web && bun run screenshots
//
// Run it after a visible change to the dashboard. It builds the binary with the dashboard
// embedded (`make build`), seeds throwaway databases, writes PNGs to .github/assets/ and WebPs to
// apps/web/public/landing/, then builds again so the binary embeds the new pictures.

import { type ChildProcess, spawn, spawnSync } from "node:child_process"
import { mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { type Browser, chromium, type Page } from "@playwright/test"

const PORT = 18090
const ORIGIN = `http://localhost:${PORT}`
const ROOT = join(import.meta.dirname, "..", "..", "..")
const BINARY = join(ROOT, "bin", "analytics")
const OUT = join(ROOT, ".github", "assets")
const DAYS_OF_HISTORY = "365"
const SITE_NAME = "Fjord Labs Blog"

const SCREEN = { width: 1440, height: 900 }
const PIXEL_RATIO = 2

// The landing page shows the public demo as visitors will find it: DEMO=1 and `seed -public`.
const DEMO_PORT = 18091
const DEMO_ORIGIN = `http://localhost:${DEMO_PORT}`
const LANDING_OUT = join(ROOT, "apps", "web", "public", "landing")
// Phones and tablets get their own pictures: the wide one, scaled down to them, is too small to
// read. Must match the sizes in src/routes/home/product-showcase.tsx.
const LANDING_SIZES = {
  wide: { width: 1280, height: 800, suffix: "" },
  tablet: { width: 720, height: 540, suffix: "-tablet" },
  phone: { width: 400, height: 500, suffix: "-phone" },
}
// A picture that starts at a card leaves this much room above it, so the card's edge shows.
const CARD_MARGIN = 12
const LANDING_SITE = "/sites/coffeeroasts"
// Must match VIEWS in src/routes/home/product-showcase.tsx. Realtime is left out: what it shows
// depends on the hour the script runs.
// Every view opens with the same row of site totals, so a picture of the top of each would look
// the same. narrowFrom is the heading the phone and tablet pictures start at; wideFrom, when set,
// is the heading the wide picture scrolls to, so it shows what that view adds.
const LANDING_VIEWS = [
  { name: "overview", path: "", narrowFrom: "Visitors" },
  {
    name: "sources",
    path: "/sources",
    narrowFrom: "Top referrers over time",
    wideFrom: "Top referrers over time",
  },
  {
    name: "events",
    path: "/events",
    narrowFrom: "Top events over time",
    wideFrom: "Top events over time",
  },
]
// A whole calendar month against the one before: the shop's weekly newsletter and its sale on
// payday (the 20th) both show, and no line drops at the end the way today's would.
const LANDING_PERIOD = "period=last_month"
const WEBP_QUALITY = 0.82

const SERVER_START_TIMEOUT_MS = 30_000
// Charts draw after their data arrives; this lets the last one finish before the picture.
const SETTLE_MS = 1_000

type Theme = "dark" | "light"
type LandingSize = keyof typeof LANDING_SIZES

async function main() {
  run("make", ["build"])
  for (const origin of [ORIGIN, DEMO_ORIGIN]) {
    if (await serverAnswers(origin)) {
      throw new Error(`something already answers on ${origin}; stop it first`)
    }
  }

  const dataDir = mkdtempSync(join(tmpdir(), "analytics-screenshots-"))
  let server: ChildProcess | undefined
  let browser: Browser | undefined
  try {
    const env = serverEnv(join(dataDir, "screenshots.db"))
    run(BINARY, ["seed", "-reset", "-days", DAYS_OF_HISTORY], env)
    server = spawn(BINARY, ["serve"], { env, stdio: "inherit" })
    await waitForServer(server)

    browser = await chromium.launch()
    await shootTheme(browser, "dark")
    await shootTheme(browser, "light")
    await stop(server)
    server = undefined

    const demoEnv = demoServerEnv(join(dataDir, "demo.db"))
    run(BINARY, ["seed", "-public"], demoEnv)
    server = spawn(BINARY, ["serve"], { env: demoEnv, stdio: "inherit" })
    await waitForServer(server, DEMO_ORIGIN)
    await shootLanding(browser, "dark")
    await shootLanding(browser, "light")
  } finally {
    await browser?.close()
    if (server) {
      await stop(server)
    }
    rmSync(dataDir, { recursive: true, force: true })
  }
  // The first build embedded the pictures from before this run.
  run("make", ["build"])
}

function serverEnv(databasePath: string): NodeJS.ProcessEnv {
  return {
    ...process.env,
    DATABASE_PATH: databasePath,
    ADDR: `127.0.0.1:${PORT}`,
    PUBLIC_URL: ORIGIN,
    DEV_LOGIN: "1",
    GITHUB_CLIENT_ID: "",
    GITHUB_CLIENT_SECRET: "",
    LOG_LEVEL: "warn",
  }
}

function demoServerEnv(databasePath: string): NodeJS.ProcessEnv {
  return {
    ...process.env,
    DATABASE_PATH: databasePath,
    ADDR: `127.0.0.1:${DEMO_PORT}`,
    PUBLIC_URL: DEMO_ORIGIN,
    DEMO: "1",
    DEV_LOGIN: "",
    GITHUB_CLIENT_ID: "",
    GITHUB_CLIENT_SECRET: "",
    TRACKER_SCRIPT_URL: "",
    TRACKER_SITE_ID: "",
    LOG_LEVEL: "warn",
  }
}

function run(command: string, args: string[], env = process.env) {
  const result = spawnSync(command, args, { cwd: ROOT, env, stdio: "inherit" })
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed`)
  }
}

/** Stops the server and waits until it has closed its database. */
async function stop(server: ChildProcess) {
  if (server.exitCode !== null) {
    return
  }
  const exited = new Promise((resolve) => server.once("exit", resolve))
  server.kill("SIGTERM")
  await exited
}

async function serverAnswers(origin: string): Promise<boolean> {
  return fetch(`${origin}/healthz`).then(
    (response) => response.ok,
    () => false
  )
}

async function waitForServer(server: ChildProcess, origin = ORIGIN) {
  const deadline = Date.now() + SERVER_START_TIMEOUT_MS
  while (Date.now() < deadline) {
    if (server.exitCode !== null) {
      throw new Error(`the server stopped with exit code ${server.exitCode}`)
    }
    if (await serverAnswers(origin)) {
      return
    }
    await new Promise((resolve) => setTimeout(resolve, 200))
  }
  throw new Error(`the server did not answer on ${origin} in time`)
}

async function shootTheme(browser: Browser, theme: Theme) {
  const context = await browser.newContext({
    baseURL: ORIGIN,
    viewport: SCREEN,
    deviceScaleFactor: PIXEL_RATIO,
    reducedMotion: "reduce",
  })
  await context.addInitScript((chosen) => {
    localStorage.setItem("theme", chosen)
  }, theme)
  const page = await context.newPage()

  await signIn(page)
  const site = await openSite(page)

  await save(page, `overview-${theme}`)

  await page.goto(`${site}/realtime`)
  await save(page, `realtime-${theme}`)

  await page.goto(`${site}/pages`)
  await page.getByRole("row").nth(1).getByRole("button").first().click()
  await page.getByRole("dialog").waitFor()
  await save(page, `detail-${theme}`)

  await context.close()
}

async function signIn(page: Page) {
  await page.goto("/")
  await page.getByRole("link", { name: "Open demo dashboard" }).click()
  await page.waitForURL(/\/sites$/)
}

/** Opens the demo site's overview and returns its path, such as /sites/abc123. */
async function openSite(page: Page): Promise<string> {
  await page.getByRole("link", { name: new RegExp(SITE_NAME) }).click()
  await page.waitForURL(/\/sites\/[^/?]+(\?.*)?$/)
  return new URL(page.url()).pathname
}

async function save(page: Page, name: string) {
  await page.waitForLoadState("networkidle")
  await page.waitForTimeout(SETTLE_MS)
  await page.screenshot({ path: join(OUT, `${name}.png`) })
}

/** The demo shop's views for the landing page, as WebP, which Playwright cannot write itself. */
async function shootLanding(browser: Browser, theme: Theme) {
  for (const size of Object.keys(LANDING_SIZES) as LandingSize[]) {
    await shootLandingViews(browser, theme, size)
  }
}

async function shootLandingViews(
  browser: Browser,
  theme: Theme,
  size: LandingSize
) {
  const { width, height, suffix } = LANDING_SIZES[size]
  const context = await browser.newContext({
    baseURL: DEMO_ORIGIN,
    viewport: { width, height },
    deviceScaleFactor: PIXEL_RATIO,
    reducedMotion: "reduce",
  })
  await context.addInitScript((chosen) => {
    localStorage.setItem("theme", chosen)
  }, theme)
  const page = await context.newPage()
  for (const view of LANDING_VIEWS) {
    await page.goto(`${LANDING_SITE}${view.path}?${LANDING_PERIOD}`)
    await page.waitForLoadState("networkidle")
    await page.waitForTimeout(SETTLE_MS)
    let png: Buffer
    if (size === "wide") {
      if (view.wideFrom) {
        await scrollBelowHeader(page, view.wideFrom)
      }
      png = await page.screenshot()
    } else {
      png = await cardScreenshot(page, view.narrowFrom, { width, height })
    }
    const name = `${view.name}-${theme}${suffix}.webp`
    writeFileSync(join(LANDING_OUT, name), await toWebp(browser, png))
  }
  await context.close()
}

/** A picture of the page, `size` big, from the card with the heading `from` down. */
async function cardScreenshot(
  page: Page,
  from: string,
  size: { width: number; height: number }
): Promise<Buffer> {
  const heading = page.getByText(from, { exact: true }).first()
  const cardTop = await heading.evaluate(borderedAncestorTop)
  const top = Math.max(0, cardTop - CARD_MARGIN)
  return page.screenshot({
    fullPage: true,
    clip: { x: 0, y: top, ...size },
  })
}

/** Scrolls the card with the heading `from` up to just under the dashboard's sticky header. */
async function scrollBelowHeader(page: Page, from: string) {
  const heading = page.getByText(from, { exact: true }).first()
  const cardTop = await heading.evaluate(borderedAncestorTop)
  const headerHeight = await page
    .locator("header")
    .first()
    .evaluate((header) => header.getBoundingClientRect().height)
  await page.evaluate(
    (top) => window.scrollTo(0, top),
    cardTop - headerHeight - CARD_MARGIN
  )
}

/** Runs in the page: the top of the nearest element around `element` with a top border. */
function borderedAncestorTop(element: Element): number {
  let card: Element | null = element
  while (card && getComputedStyle(card).borderTopWidth === "0px") {
    card = card.parentElement
  }
  const box = (card ?? element).getBoundingClientRect()
  return box.top + window.scrollY
}

/** Re-encodes a PNG as WebP with the browser's own encoder. */
async function toWebp(browser: Browser, png: Buffer): Promise<Buffer> {
  const page = await browser.newPage()
  const dataURL = await page.evaluate(
    async ({ base64, quality }) => {
      const image = new Image()
      image.src = `data:image/png;base64,${base64}`
      await image.decode()
      const canvas = document.createElement("canvas")
      canvas.width = image.naturalWidth
      canvas.height = image.naturalHeight
      canvas.getContext("2d")?.drawImage(image, 0, 0)
      return canvas.toDataURL("image/webp", quality)
    },
    { base64: png.toString("base64"), quality: WEBP_QUALITY }
  )
  await page.close()
  const base64 = dataURL.slice(dataURL.indexOf(",") + 1)
  return Buffer.from(base64, "base64")
}

await main()
