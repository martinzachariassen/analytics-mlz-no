/// <reference lib="dom" />

// Takes the README screenshots, the GitHub social preview and the landing page's pictures of the
// public demo from freshly seeded servers:
//
//   cd apps/web && bun run screenshots
//
// Run it after a visible change to the dashboard. It builds the binary with the dashboard
// embedded (`make build`), seeds throwaway databases, writes PNGs to .github/assets/ and WebPs
// to apps/web/public/landing/.

import { type ChildProcess, spawn, spawnSync } from "node:child_process"
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs"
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
const SOCIAL = { width: 1280, height: 640 }

// The landing page shows the public demo as visitors will find it: DEMO=1 and `seed -public`.
const DEMO_PORT = 18091
const DEMO_ORIGIN = `http://localhost:${DEMO_PORT}`
const LANDING_OUT = join(ROOT, "apps", "web", "public", "landing")
const LANDING_SCREEN = { width: 1280, height: 800 }
const LANDING_SITE = "/sites/coffeeroasts"
// Must match VIEWS in src/routes/home/product-showcase.tsx. Realtime is left out: what it shows
// depends on the hour the script runs.
const LANDING_VIEWS = [
  { name: "overview", path: "" },
  { name: "sources", path: "/sources" },
  { name: "events", path: "/events" },
]
// Whole days only, ending yesterday: today is still filling up and would make every line drop.
const LANDING_DAYS = 30
const DAY_MS = 24 * 60 * 60 * 1000
const WEBP_QUALITY = 0.82

const SERVER_START_TIMEOUT_MS = 30_000
// Charts draw after their data arrives; this lets the last one finish before the picture.
const SETTLE_MS = 1_000

type Theme = "dark" | "light"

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
    await shootSocialPreview(browser)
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
  const context = await browser.newContext({
    baseURL: DEMO_ORIGIN,
    viewport: LANDING_SCREEN,
    deviceScaleFactor: PIXEL_RATIO,
    reducedMotion: "reduce",
  })
  await context.addInitScript((chosen) => {
    localStorage.setItem("theme", chosen)
  }, theme)
  const page = await context.newPage()
  const period = landingPeriod()
  for (const view of LANDING_VIEWS) {
    await page.goto(`${LANDING_SITE}${view.path}?${period}`)
    await page.waitForLoadState("networkidle")
    await page.waitForTimeout(SETTLE_MS)
    const png = await page.screenshot()
    const webp = await toWebp(browser, png)
    writeFileSync(join(LANDING_OUT, `${view.name}-${theme}.webp`), webp)
  }
  await context.close()
}

/** The query for the last LANDING_DAYS whole days, in the dashboard's own URL format. */
function landingPeriod(): string {
  const yesterday = new Date(Date.now() - DAY_MS)
  const first = new Date(yesterday.getTime() - (LANDING_DAYS - 1) * DAY_MS)
  const query = new URLSearchParams({
    period: "custom",
    from: localDay(first),
    to: localDay(yesterday),
  })
  return query.toString()
}

function localDay(date: Date): string {
  const month = String(date.getMonth() + 1).padStart(2, "0")
  const day = String(date.getDate()).padStart(2, "0")
  return `${date.getFullYear()}-${month}-${day}`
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

/** A 1280×640 card for links to the repository: the name, one line, and the dashboard. */
async function shootSocialPreview(browser: Browser) {
  const overview = readFileSync(join(OUT, "overview-dark.png")).toString(
    "base64"
  )
  const page = await browser.newPage({ viewport: SOCIAL })
  await page.setContent(socialPreviewHtml(overview))
  await page.screenshot({ path: join(OUT, "social-preview.png") })
  await page.close()
}

function socialPreviewHtml(overviewBase64: string): string {
  return `<!DOCTYPE html>
<html>
<head>
<style>
  body {
    margin: 0;
    width: ${SOCIAL.width}px;
    height: ${SOCIAL.height}px;
    overflow: hidden;
    background: #0c0d10;
    color: #f4f5f7;
    font-family: -apple-system, "Segoe UI", Helvetica, Arial, sans-serif;
  }
  .text {
    position: absolute;
    left: 72px;
    top: 72px;
    width: 1136px;
  }
  h1 {
    margin: 0;
    font-size: 64px;
    letter-spacing: -0.02em;
  }
  p {
    margin: 16px 0 0;
    font-size: 30px;
    color: #a3a8b3;
  }
  img {
    position: absolute;
    left: 72px;
    top: 260px;
    width: 1136px;
    border-radius: 12px;
    border: 1px solid #2a2d35;
  }
</style>
</head>
<body>
  <div class="text">
    <h1>analytics-mlz-no</h1>
    <p>Cookie-free web analytics. One Go binary, one SQLite file, a 1.1 KB script.</p>
  </div>
  <img alt="" src="data:image/png;base64,${overviewBase64}">
</body>
</html>`
}

await main()
