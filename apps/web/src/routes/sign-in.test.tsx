// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen } from "@testing-library/react"
import { createMemoryRouter, RouterProvider } from "react-router"
import { afterEach, describe, expect, it } from "vitest"

import { SignInPage } from "@/routes/sign-in"
import { mockFetch } from "@/test/render"

afterEach(cleanup)

const config = {
  providers: ["github"],
  public_url: "https://stats.example.com",
  demo_url: "https://demo.example.com",
  tracking: { script: "https://t.example.com/api/script.js", site: "abc" },
  signed_in: false,
}

function renderSignIn(authConfig: unknown, url = "/") {
  mockFetch({ "/api/auth/config": authConfig })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const router = createMemoryRouter(
    [
      { path: "/", element: <SignInPage /> },
      { path: "/sites", element: <p>Signed in</p> },
    ],
    { initialEntries: [url] }
  )
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
}

describe("SignInPage", () => {
  it("offers sign-in, without the demo or the tracking script", async () => {
    renderSignIn(config)
    const signIn = await screen.findByRole("link", {
      name: "Sign in with GitHub",
    })
    expect(signIn.getAttribute("href")).toBe(
      "https://stats.example.com/api/auth/github/login"
    )
    expect(screen.queryByRole("link", { name: /demo/i })).toBeNull()
    expect(document.querySelector("script")).toBeNull()
  })

  it("stays out of search engines", () => {
    renderSignIn(config)
    const robots = document.querySelector('meta[name="robots"]')
    expect(robots?.getAttribute("content")).toBe("noindex, nofollow")
  })

  it("sends a signed-in user to their sites", async () => {
    renderSignIn({ ...config, signed_in: true })
    expect(await screen.findByText("Signed in")).toBeTruthy()
  })

  it("says why sign-in failed", async () => {
    renderSignIn(config, "/?auth_error=denied")
    expect(await screen.findByText("Sign-in was cancelled.")).toBeTruthy()
  })

  it("says when no sign-in is configured", async () => {
    renderSignIn({ ...config, providers: [] })
    expect(await screen.findByText("Sign-in is not configured")).toBeTruthy()
  })
})
