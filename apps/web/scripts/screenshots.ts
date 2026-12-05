// Takes the README screenshots and the GitHub social preview from a freshly seeded server:
//
//   cd apps/web && bun run screenshots
//
// Run it after a visible change to the dashboard. It builds the binary with the dashboard
// embedded (`make build`), seeds a throwaway database and writes PNGs to .github/assets/.

import { type ChildProcess, spawn, spawnSync } from "node:child_process"
import { mkdtempSync, readFileSync, rmSync } from "node:fs"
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

const SERVER_START_TIMEOUT_MS = 30_000
// Charts draw after their data arrives; this lets the last one finish before the picture.
const SETTLE_MS = 1_000

type Theme = "dark" | "light"

async function main() {
  run("make", ["build"])
  if (await serverAnswers()) {
    throw new Error(`something already answers on ${ORIGIN}; stop it first`)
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

async function serverAnswers(): Promise<boolean> {
  return fetch(`${ORIGIN}/healthz`).then(
    (response) => response.ok,
    () => false
  )
}

async function waitForServer(server: ChildProcess) {
  const deadline = Date.now() + SERVER_START_TIMEOUT_MS
  while (Date.now() < deadline) {
    if (server.exitCode !== null) {
      throw new Error(`the server stopped with exit code ${server.exitCode}`)
    }
    if (await serverAnswers()) {
      return
    }
    await new Promise((resolve) => setTimeout(resolve, 200))
  }
  throw new Error(`the server did not answer on ${ORIGIN} in time`)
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
