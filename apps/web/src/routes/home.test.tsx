// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import { createMemoryRouter, RouterProvider } from "react-router"
import { afterEach, describe, expect, it } from "vitest"

import { ThemeProvider } from "@/components/theme-provider"
import { resetTracker } from "@/lib/tracking"
import { HomePage } from "@/routes/home"
import { mockFetch } from "@/test/render"

afterEach(() => {
  cleanup()
  resetTracker()
  for (const script of document.querySelectorAll("script")) script.remove()
})

const config = {
  providers: ["github"],
  public_url: "https://stats.example.com",
  demo_url: "https://demo.example.com",
  tracking: { script: "https://t.example.com/api/script.js", site: "abc" },
}
const notSignedIn = () =>
  new Response(JSON.stringify({ error: "not signed in" }), { status: 401 })
const trackerScript = () =>
  document.querySelector('script[src="https://t.example.com/api/script.js"]')

function renderHome(routes: Record<string, unknown>) {
  mockFetch(routes)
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
}

describe("HomePage", () => {
  it("links to the demo and counts a visitor who is not signed in", async () => {
    renderHome({ "/api/auth/me": notSignedIn, "/api/auth/config": config })
    const demo = await screen.findAllByRole("link", { name: /live demo/i })
    expect(demo.map((link) => link.getAttribute("href"))).toEqual([
      "https://demo.example.com",
      "https://demo.example.com",
    ])
    expect(demo[0]?.dataset.mlzEvent).toBe("demo-open")
    await waitFor(() => expect(trackerScript()).toBeTruthy())
  })

  it("does not count a signed-in user", async () => {
    renderHome({
      "/api/auth/me": { login: "martin", provider: "github" },
      "/api/auth/config": config,
    })
    expect(await screen.findByText("Signed in")).toBeTruthy()
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(trackerScript()).toBeNull()
  })

  it("loads nothing and shows no demo link when the server names neither", async () => {
    renderHome({
      "/api/auth/me": notSignedIn,
      "/api/auth/config": { providers: ["github"], public_url: "" },
    })
    expect(
      await screen.findByRole("link", { name: /Sign in with GitHub/ })
    ).toBeTruthy()
    expect(screen.queryByRole("link", { name: /live demo/i })).toBeNull()
    expect(trackerScript()).toBeNull()
  })
})
