// @vitest-environment happy-dom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { toast } from "sonner"
import { afterEach, describe, expect, it, vi } from "vitest"

import { CodeBlock, ScriptTag } from "@/components/tracking-snippet"
import { mockFetch } from "@/test/render"

vi.mock("sonner", () => ({ toast: { error: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function clipboard(writeText: () => Promise<void>) {
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  })
}

describe("CodeBlock", () => {
  it("copies the code", async () => {
    const writeText = vi.fn(() => Promise.resolve())
    clipboard(writeText)
    render(<CodeBlock code="<script></script>" />)
    await userEvent.click(
      screen.getByRole("button", { name: "Copy to clipboard" })
    )
    expect(writeText).toHaveBeenCalledWith("<script></script>")
    expect(toast.error).not.toHaveBeenCalled()
  })

  it("selects the code and says so when the clipboard is not available", async () => {
    clipboard(() =>
      Promise.reject(new DOMException("denied", "NotAllowedError"))
    )
    render(<CodeBlock code="<script></script>" />)
    await userEvent.click(
      screen.getByRole("button", { name: "Copy to clipboard" })
    )
    await waitFor(() => expect(toast.error).toHaveBeenCalled())
    expect(getSelection()?.toString()).toBe("<script></script>")
  })
})

describe("ScriptTag", () => {
  function renderTag(config: unknown) {
    mockFetch({ "/api/auth/config": config })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <ScriptTag siteId="abc" />
      </QueryClientProvider>
    )
  }

  it("loads the script from the origin the server names", async () => {
    renderTag({ tracker_origin: "https://t.example.com" })
    expect(
      await screen.findByText(
        '<script defer src="https://t.example.com/api/script.js" data-site="abc"></script>'
      )
    ).toBeTruthy()
  })

  it.each([
    ["the server names none", {}],
    ["the server fails", new Response("{}", { status: 500 })],
  ])("loads it from the dashboard's own origin when %s", async (_, config) => {
    renderTag(config)
    expect(
      await screen.findByText(
        `<script defer src="${window.location.origin}/api/script.js" data-site="abc"></script>`
      )
    ).toBeTruthy()
  })
})
