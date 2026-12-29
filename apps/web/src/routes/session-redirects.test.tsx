// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { act, cleanup, render, screen, waitFor } from "@testing-library/react"
import { StrictMode } from "react"
import { createMemoryRouter, Outlet, RouterProvider } from "react-router"
import { afterEach, describe, expect, it, vi } from "vitest"

import { ThemeProvider } from "@/components/theme-provider"
import { TooltipProvider } from "@/components/ui/tooltip"
import { AppLayout } from "@/routes/app-layout"
import { SignInPage } from "@/routes/sign-in"
import { mockFetch } from "@/test/render"

// AppLayout preloads the site pages on mount. Loading them, charts and all, competes with the
// redirects under test, and on a slow CI runner it outlasted findByRole's one-second wait.
vi.mock("@/routes/site/layout", () => ({}))
vi.mock("@/routes/site/overview", () => ({}))

afterEach(() => {
  cleanup()
  sessionStorage.clear()
})

const unauthorized = () =>
  new Response(JSON.stringify({ error: "not signed in" }), { status: 401 })
const user = { login: "martin", provider: "github" }
const config = (signedIn: boolean) => ({
  providers: ["github"],
  public_url: "https://stats.example.com",
  signed_in: signedIn,
})
const signedOut = {
  "/api/auth/me": unauthorized,
  "/api/auth/config": config(false),
  "/api/sites": unauthorized,
}
const signedIn = {
  "/api/auth/me": user,
  "/api/auth/config": config(true),
  "/api/sites": [],
}

/** Each call is a fresh page load in the same tab: sessionStorage is all that is kept. */
function load(url: string, routes: Record<string, unknown>) {
  cleanup()
  const calls = mockFetch(routes)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: 30_000 } },
  })
  const router = createMemoryRouter(
    [
      { path: "/", element: <SignInPage /> },
      {
        element: <AppLayout />,
        children: [
          { path: "/sites", element: <p>The list</p> },
          { path: "/sites/:id/*", element: <Outlet /> },
        ],
      },
    ],
    { initialEntries: [url] }
  )
  render(
    <StrictMode>
      <QueryClientProvider client={client}>
        <ThemeProvider>
          <TooltipProvider>
            <RouterProvider router={router} />
          </TooltipProvider>
        </ThemeProvider>
      </QueryClientProvider>
    </StrictMode>
  )
  const path = () => {
    const { pathname, search } = router.state.location
    return pathname + search
  }
  return { calls, client, router, path }
}

const signInLink = () =>
  screen.findByRole("link", { name: "Sign in with GitHub" })

describe("signing in", () => {
  it("leads to the page that was asked for, once", async () => {
    load("/sites/abc/pages?period=30d", signedOut)
    await signInLink()

    const after = load("/", signedIn)
    await waitFor(() =>
      expect(after.path()).toBe("/sites/abc/pages?period=30d")
    )

    const later = load("/", signedIn)
    await waitFor(() => expect(later.path()).toBe("/sites"))
  })

  it("never follows a remembered address outside the dashboard", async () => {
    sessionStorage.setItem("mlz_return_path", "//evil.example")
    const page = load("/", signedIn)
    await waitFor(() => expect(page.path()).toBe("/sites"))
  })
})

describe("a session that ended in another tab", () => {
  it("ends at sign-in, though the cache still says signed in", async () => {
    const routes: Record<string, unknown> = { ...signedIn }
    const { calls, client, path } = load("/", routes)
    await screen.findByText("The list")

    Object.assign(routes, signedOut)
    await act(() => client.refetchQueries({ queryKey: ["me"] }))
    await signInLink()
    const settled = calls.length
    await act(() => new Promise((resolve) => setTimeout(resolve, 100)))
    expect(path()).toBe("/")
    expect(calls.length).toBe(settled)
  })
})
