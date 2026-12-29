// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { createMemoryRouter, RouterProvider } from "react-router"
import { afterEach, describe, expect, it, vi } from "vitest"

import { ThemeProvider } from "@/components/theme-provider"
import { resetTracker } from "@/lib/tracking"
import { HomePage } from "@/routes/home"
import { mockFetch } from "@/test/render"

afterEach(() => {
  cleanup()
  resetTracker()
  delete window.mlz
  for (const script of document.querySelectorAll("script")) script.remove()
})

const config = {
  providers: ["github"],
  public_url: "https://stats.example.com",
  demo_url: "https://demo.example.com",
  tracking: { script: "https://t.example.com/api/script.js", site: "abc" },
  signed_in: false,
}
const trackerScript = () =>
  document.querySelector('script[src="https://t.example.com/api/script.js"]')

function renderHome(routes: Record<string, unknown>) {
  const calls = mockFetch(routes)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const router = createMemoryRouter(
    [
      { path: "/", element: <HomePage /> },
      { path: "/sites", element: <p>Signed in</p> },
    ],
    { initialEntries: ["/"] }
  )
  render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <RouterProvider router={router} />
      </ThemeProvider>
    </QueryClientProvider>
  )
  return calls
}

describe("HomePage", () => {
  it("links to the demo and counts a visitor who is not signed in", async () => {
    renderHome({ "/api/auth/config": config })
    const demo = await screen.findAllByRole("link", { name: /live demo/i })
    expect(demo.map((link) => link.getAttribute("href"))).toEqual([
      "https://demo.example.com",
      "https://demo.example.com",
      "https://demo.example.com/sites/coffeeroasts",
      "https://demo.example.com",
    ])
    expect(demo.map((link) => link.dataset.mlzEventPosition)).toEqual([
      "header",
      "hero",
      "preview",
      "closing",
    ])
    expect(demo.every((link) => link.dataset.mlzEvent === "demo-open")).toBe(
      true
    )
    await waitFor(() => expect(trackerScript()).toBeTruthy())
  })

  it("keeps sign-in in the header when there is a demo", async () => {
    renderHome({ "/api/auth/config": config })
    const signIn = await screen.findAllByRole("link", { name: "Sign in" })
    expect(signIn.map((link) => link.dataset.mlzEventPosition)).toEqual([
      "header",
    ])
    expect(signIn[0]?.getAttribute("href")).toBe(
      "https://stats.example.com/api/auth/github/login"
    )
    expect(
      screen.queryByRole("link", { name: /Sign in with GitHub/ })
    ).toBeNull()
    expect(screen.getByText(/No sign-up/)).toBeTruthy()
  })

  it("gives the hero one main action when the dev login and a demo are both on", async () => {
    renderHome({
      "/api/auth/config": { ...config, providers: ["dev"] },
    })
    expect(
      await screen.findByRole("link", { name: "Open demo dashboard" })
    ).toBeTruthy()
    const demo = screen.getAllByRole("link", { name: /live demo/i })
    expect(demo.map((link) => link.dataset.mlzEventPosition)).not.toContain(
      "hero"
    )
    expect(screen.queryByText(/No sign-up/)).toBeNull()
  })

  it("counts clicks on the self-host links", async () => {
    renderHome({ "/api/auth/config": config })
    const selfHost = await screen.findAllByRole("link", { name: /Self-host/ })
    expect(selfHost.map((link) => link.dataset.mlzEventPosition)).toEqual([
      "header",
      "hero",
    ])
    expect(
      selfHost.every((link) => link.dataset.mlzEvent === "self-host")
    ).toBe(true)
  })

  it("counts a FAQ question when it is opened, by its id", async () => {
    renderHome({ "/api/auth/config": config })
    await waitFor(() => expect(trackerScript()).toBeTruthy())
    const api = { track: vi.fn(), pageview: vi.fn() }
    window.mlz = api
    trackerScript()?.dispatchEvent(new Event("load"))

    const question = screen.getByText("Do I need a cookie banner?")
    const details = question.closest("details")
    if (!details) throw new Error("no details element")
    details.open = true
    details.dispatchEvent(new Event("toggle"))

    expect(api.track).toHaveBeenCalledWith("faq-open", {
      question: "cookie-banner",
    })
  })

  it("links the dashboard questions to the demo pages that answer them", async () => {
    renderHome({ "/api/auth/config": config })
    const links = await screen.findAllByRole("link", {
      name: /See it in the demo/,
    })
    expect(links.map((link) => link.getAttribute("href"))).toEqual([
      "https://demo.example.com/sites/coffeeroasts/realtime",
      "https://demo.example.com/sites/coffeeroasts",
      "https://demo.example.com/sites/fjordwriting/sources",
      "https://demo.example.com/sites/coffeeroasts/events",
    ])
  })

  it("switches the dashboard picture and its demo link together", async () => {
    renderHome({ "/api/auth/config": config })
    const user = userEvent.setup()
    await user.click(await screen.findByRole("button", { name: "Events" }))

    expect(
      screen
        .getByRole("button", { name: "Events" })
        .getAttribute("aria-pressed")
    ).toBe("true")
    const picture = screen.getByRole("img", { name: /Events page/ })
    expect(picture.getAttribute("src")).toMatch(
      /^\/landing\/events-(dark|light)\.webp$/
    )
    const sources = [
      ...(picture.parentElement?.querySelectorAll("source") ?? []),
    ].map((source) => source.getAttribute("srcset"))
    expect(sources).toHaveLength(2)
    expect(sources[0]).toMatch(/^\/landing\/events-(dark|light)-phone\.webp$/)
    expect(sources[1]).toMatch(/^\/landing\/events-(dark|light)-tablet\.webp$/)
    expect(
      screen
        .getByRole("link", { name: "Open in the live demo" })
        .getAttribute("href")
    ).toBe("https://demo.example.com/sites/coffeeroasts/events")
  })

  it("loads the dashboard picture first, as the largest thing on the first screen", async () => {
    renderHome({ "/api/auth/config": config })
    const picture = await screen.findByRole("img", { name: /Overview page/ })
    expect(picture.getAttribute("fetchpriority")).toBe("high")
    expect(picture.className).not.toContain("fade-in")
  })

  it("never calls /api/auth/me, whose 401 a browser logs as an error", async () => {
    const calls = renderHome({ "/api/auth/config": config })
    await waitFor(() => expect(trackerScript()).toBeTruthy())
    expect(calls).not.toContain("/api/auth/me")
  })

  it("does not count a signed-in user", async () => {
    renderHome({
      "/api/auth/config": { ...config, signed_in: true },
    })
    // The redirect follows the config's answer, so the effect that would add the script has run.
    expect(await screen.findByText("Signed in")).toBeTruthy()
    expect(trackerScript()).toBeNull()
  })

  it("loads nothing and shows no demo link when the server names neither", async () => {
    renderHome({
      "/api/auth/config": {
        providers: ["github"],
        public_url: "",
        signed_in: false,
      },
    })
    expect(
      await screen.findByRole("link", { name: /Sign in with GitHub/ })
    ).toBeTruthy()
    expect(screen.queryByRole("link", { name: /live demo/i })).toBeNull()
    expect(
      screen.queryByRole("link", { name: /See it in the demo/ })
    ).toBeNull()
    expect(screen.queryByText(/No sign-up/)).toBeNull()
    expect(trackerScript()).toBeNull()
  })
})
