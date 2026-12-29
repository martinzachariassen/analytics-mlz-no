// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, render, screen, waitFor } from "@testing-library/react"
import { createMemoryRouter, RouterProvider } from "react-router"
import { afterEach, describe, expect, it } from "vitest"

import { ThemeProvider } from "@/components/theme-provider"
import { TooltipProvider } from "@/components/ui/tooltip"
import { resetTracker } from "@/lib/tracking"
import { AppLayout } from "@/routes/app-layout"
import { mockFetch } from "@/test/render"

afterEach(() => {
  cleanup()
  resetTracker()
  for (const script of document.querySelectorAll("script")) script.remove()
})

const config = {
  providers: ["github"],
  public_url: "https://stats.example.com",
  tracking: { script: "https://t.example.com/api/script.js", site: "abc" },
}
const trackerScript = () =>
  document.querySelector('script[src="https://t.example.com/api/script.js"]')

function renderApp(
  routes: Record<string, unknown>,
  cachedConfig?: typeof config
) {
  mockFetch(routes)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  if (cachedConfig) client.setQueryData(["auth-config"], cachedConfig)
  const router = createMemoryRouter(
    [
      { path: "/", element: <p>Home page</p> },
      {
        element: <AppLayout />,
        children: [{ path: "/sites", element: <p>Page content</p> }],
      },
    ],
    { initialEntries: ["/sites"] }
  )
  render(
    <QueryClientProvider client={client}>
      <ThemeProvider>
        <TooltipProvider>
          <RouterProvider router={router} />
        </TooltipProvider>
      </ThemeProvider>
    </QueryClientProvider>
  )
  return { client, router }
}

const user = { login: "martin", provider: "github" }
const serverError = () =>
  new Response(JSON.stringify({ error: "boom" }), { status: 503 })

describe("AppLayout", () => {
  it("never loads the tracking script for a signed-in user", async () => {
    // With the config already cached, nothing waits on a request: had the page wanted the
    // script, it would have added it by the time the page shows.
    renderApp(
      {
        "/api/auth/me": user,
        "/api/auth/config": config,
        "/api/sites": [],
      },
      config
    )
    expect(await screen.findByText("Page content")).toBeTruthy()
    expect(trackerScript()).toBeNull()
    expect(screen.queryByRole("link", { name: "Self-host it" })).toBeNull()
  })

  it("loads the tracking script on the public demo", async () => {
    renderApp({
      "/api/auth/me": { login: "demo", provider: "demo", demo: true },
      "/api/auth/config": config,
      "/api/sites": [],
    })
    expect(await screen.findByText("Page content")).toBeTruthy()
    await waitFor(() => expect(trackerScript()).toBeTruthy())
    const selfHost = screen.getByRole("link", { name: "Self-host it" })
    expect(selfHost.getAttribute("href")).toContain("/docs/self-hosting.md")
    expect(selfHost.dataset.mlzEvent).toBe("demo-exit")
  })

  it("keeps the app when a background re-check of the user fails", async () => {
    const routes: Record<string, unknown> = {
      "/api/auth/me": user,
      "/api/sites": [],
    }
    const { client } = renderApp(routes)
    expect(await screen.findByText("Page content")).toBeTruthy()

    routes["/api/auth/me"] = serverError
    await act(() => client.refetchQueries({ queryKey: ["me"] }))
    expect(screen.getByText("Page content")).toBeTruthy()
    expect(screen.queryByRole("alert")).toBeNull()
  })

  it("shows the error when the first check fails", async () => {
    renderApp({ "/api/auth/me": serverError, "/api/sites": [] })
    expect((await screen.findByRole("alert")).textContent).toContain(
      "Could not reach the server"
    )
    expect(screen.queryByText("Page content")).toBeNull()
  })

  it("sends a visitor without a session to the home page", async () => {
    const { router } = renderApp({
      "/api/auth/me": () =>
        new Response(JSON.stringify({ error: "not signed in" }), {
          status: 401,
        }),
    })
    expect(await screen.findByText("Home page")).toBeTruthy()
    expect(router.state.location.pathname).toBe("/")
  })
})
