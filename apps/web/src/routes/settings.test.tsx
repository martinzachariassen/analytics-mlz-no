// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { createMemoryRouter, RouterProvider } from "react-router"
import { toast } from "sonner"
import { afterEach, describe, expect, it, vi } from "vitest"

import { SettingsPage } from "@/routes/settings"
import { site } from "@/test/fixtures"
import { mockFetch } from "@/test/render"

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
afterEach(() => {
  cleanup()
  vi.mocked(toast.success).mockClear()
  vi.mocked(toast.error).mockClear()
})

function renderSettings(
  routes: Record<string, unknown>,
  url = "/sites/abc/settings"
) {
  const calls = mockFetch(routes)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const router = createMemoryRouter(
    [
      { path: "/sites", element: <p>All sites</p> },
      { path: "/sites/:id/settings", element: <SettingsPage /> },
    ],
    { initialEntries: [url] }
  )
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return { calls, client, router }
}

const base = {
  "/api/sites/abc/goals": [],
}

describe("SettingsPage", () => {
  it("renames the site and updates the cached site", async () => {
    let sent: unknown
    const { client } = renderSettings({
      ...base,
      "/api/sites/abc": (init: RequestInit | undefined) => {
        if (init?.method === "PATCH") {
          sent = JSON.parse(String(init.body))
          return site({ name: "Diary", domain: "diary.example" })
        }
        return site()
      },
    })
    const user = userEvent.setup()
    const name = await screen.findByLabelText("Name")
    await user.clear(name)
    await user.type(name, "Diary")
    const domain = screen.getByLabelText("Domain")
    await user.clear(domain)
    await user.type(domain, "diary.example")
    await user.click(screen.getByRole("button", { name: "Save" }))

    await waitFor(() =>
      expect(sent).toEqual({ name: "Diary", domain: "diary.example" })
    )
    expect(toast.success).toHaveBeenCalledWith("Site updated")
    expect(client.getQueryData(["site", "abc"])).toMatchObject({
      name: "Diary",
    })
  })

  it("shows why a rename was refused", async () => {
    renderSettings({
      ...base,
      "/api/sites/abc": (init: RequestInit | undefined) =>
        init?.method === "PATCH"
          ? new Response(JSON.stringify({ error: "domain already in use" }), {
              status: 409,
            })
          : site(),
    })
    await userEvent.click(await screen.findByRole("button", { name: "Save" }))
    expect(await screen.findByText("domain already in use")).toBeTruthy()
  })

  it("says so in every section when the site could not be loaded", async () => {
    renderSettings({
      ...base,
      "/api/sites/abc": () =>
        new Response(JSON.stringify({ error: "boom" }), { status: 500 }),
    })
    await waitFor(() =>
      expect(screen.getAllByText(/boom/).length).toBeGreaterThanOrEqual(3)
    )
    expect(document.querySelector('[data-slot="skeleton"]')).toBeNull()
    expect(screen.getAllByRole("alert")).toHaveLength(1)
  })

  it("deletes the site only after confirming, then goes to the site list", async () => {
    const methods: string[] = []
    const { router } = renderSettings({
      ...base,
      "/api/sites": [],
      "/api/sites/abc": (init: RequestInit | undefined) => {
        methods.push(init?.method ?? "GET")
        return init?.method === "DELETE"
          ? new Response(null, { status: 204 })
          : site()
      },
    })
    const user = userEvent.setup()

    await user.click(await screen.findByRole("button", { name: "Delete site" }))
    expect(
      screen.getByRole("alertdialog", { name: "Delete Blog?" })
    ).toBeTruthy()
    await user.click(screen.getByRole("button", { name: "Cancel" }))
    expect(methods).not.toContain("DELETE")
    expect(router.state.location.pathname).toBe("/sites/abc/settings")

    await user.click(screen.getByRole("button", { name: "Delete site" }))
    await user.click(screen.getByRole("button", { name: "Delete" }))
    await waitFor(() => expect(router.state.location.pathname).toBe("/sites"))
    expect(methods).toContain("DELETE")
    expect(toast.success).toHaveBeenCalledWith("Deleted Blog")
  })

  it("forgets the deleted site's cached data once it is gone", async () => {
    const { client, router } = renderSettings({
      ...base,
      "/api/sites": [],
      "/api/sites/abc": (init: RequestInit | undefined) =>
        init?.method === "DELETE"
          ? new Response(null, { status: 204 })
          : site(),
    })
    client.setQueryData(["stats", "abc", {}, undefined], { cached: true })
    client.setQueryData(["stats", "other", {}, undefined], { cached: true })
    const user = userEvent.setup()

    await user.click(await screen.findByRole("button", { name: "Delete site" }))
    await user.click(screen.getByRole("button", { name: "Delete" }))
    await waitFor(() => expect(router.state.location.pathname).toBe("/sites"))

    expect(client.getQueryData(["site", "abc"])).toBeUndefined()
    expect(client.getQueryData(["stats", "abc", {}, undefined])).toBeUndefined()
    expect(client.getQueryData(["stats", "other", {}, undefined])).toBeTruthy()
  })

  it("deletes events in a time window only after confirming", async () => {
    const sent: unknown[] = []
    renderSettings({
      ...base,
      "/api/sites/abc": site(),
      "/api/sites/abc/purge": (init: RequestInit | undefined) => {
        sent.push(JSON.parse(String(init?.body)))
        return { deleted: 1234 }
      },
    })
    const user = userEvent.setup()
    const setTime = (label: string, value: string) =>
      fireEvent.change(screen.getByLabelText(label), { target: { value } })
    const open = await screen.findByRole("button", { name: "Delete events" })

    setTime("From", "2026-11-03T15:00")
    setTime("Until", "2026-11-03T14:00")
    await user.click(open)
    expect((await screen.findByRole("alert")).textContent).toBe(
      "The end must be after the start."
    )

    setTime("Until", "2026-11-03T16:00")
    await user.type(
      screen.getByLabelText("Only this page (optional)"),
      "/wp-login.php"
    )
    await user.click(open)
    const dialog = screen.getByRole("alertdialog")
    expect(dialog.textContent).toContain(
      "on /wp-login.php from 3 Nov 2026, 15:00 until 3 Nov 2026, 16:00"
    )
    expect(sent).toEqual([])

    await user.click(screen.getByRole("button", { name: "Delete" }))
    await waitFor(() =>
      expect(sent).toEqual([
        {
          from: new Date("2026-11-03T15:00").toISOString(),
          to: new Date("2026-11-03T16:00").toISOString(),
          path: "/wp-login.php",
        },
      ])
    )
    expect(toast.success).toHaveBeenCalledWith("Deleted 1,234 events")
  })

  it("tells the user why events could not be deleted", async () => {
    renderSettings({
      ...base,
      "/api/sites/abc": site(),
      "/api/sites/abc/purge": new Response(
        JSON.stringify({ error: "window too large" }),
        { status: 400 }
      ),
    })
    const user = userEvent.setup()
    const open = await screen.findByRole("button", { name: "Delete events" })
    fireEvent.change(screen.getByLabelText("From"), {
      target: { value: "2026-11-03T15:00" },
    })
    fireEvent.change(screen.getByLabelText("Until"), {
      target: { value: "2026-11-03T16:00" },
    })

    await user.click(open)
    await user.click(screen.getByRole("button", { name: "Delete" }))

    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith("window too large")
    )
    expect(toast.success).not.toHaveBeenCalled()
  })

  it("lists its sections and links to each one", async () => {
    const { router } = renderSettings({
      ...base,
      "/api/sites/abc": site(),
    })
    const nav = await screen.findByRole("navigation", { name: "Settings" })
    const links = Array.from(nav.querySelectorAll("a")).map(
      (a) => a.textContent
    )
    expect(links).toEqual([
      "Tracking code",
      "Goals",
      "General",
      "Delete events",
      "Delete site",
    ])
    expect(
      screen
        .getByRole("link", { name: "Tracking code" })
        .getAttribute("aria-current")
    ).toBe("location")

    await userEvent.click(screen.getByRole("link", { name: "Goals" }))
    await waitFor(() => expect(router.state.location.hash).toBe("#goals"))
    expect(
      screen.getByRole("link", { name: "Goals" }).getAttribute("aria-current")
    ).toBe("location")
    expect(document.getElementById("goals")).toBeTruthy()
  })

  it("says it is waiting while the site has no events", async () => {
    renderSettings({
      ...base,
      "/api/sites/abc": site({ first_event_at: null, last_event_at: null }),
    })
    expect((await screen.findByRole("status")).textContent).toContain(
      "Waiting for the first event"
    )
  })

  it("shows the demo read-only", async () => {
    renderSettings({
      "/api/auth/me": { login: "demo", provider: "demo", demo: true },
      "/api/sites/abc/goals": [
        { id: 1, kind: "event", value: "checkout-complete" },
      ],
      "/api/sites/abc": site(),
    })
    const nav = await screen.findByRole("navigation", { name: "Settings" })
    await waitFor(() =>
      expect(
        Array.from(nav.querySelectorAll("a")).map((a) => a.textContent)
      ).toEqual(["Tracking code", "Goals"])
    )
    expect(await screen.findByText("checkout-complete")).toBeTruthy()
    expect(screen.queryByLabelText("Add a goal")).toBeNull()
    expect(screen.queryByRole("button", { name: /Remove goal/ })).toBeNull()
    expect(screen.queryByRole("button", { name: "Delete site" })).toBeNull()
    expect(screen.queryByRole("button", { name: "Delete events" })).toBeNull()
    expect(screen.queryByLabelText("Name")).toBeNull()
  })

  it("shows no tracking code for an id taken from the URL until the server has answered", async () => {
    const hostile = '"></script><script>alert(1)</script>'
    renderSettings(
      { "/api/sites/abc/goals": [] },
      `/sites/${encodeURIComponent(hostile)}/settings`
    )
    await screen.findByRole("navigation", { name: "Settings" })
    await waitFor(() => expect(document.querySelector("pre")).toBeNull())
    expect(document.body.textContent).not.toContain("data-site")
  })
})
