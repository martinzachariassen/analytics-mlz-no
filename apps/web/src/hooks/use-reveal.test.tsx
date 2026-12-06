// @vitest-environment happy-dom
import { act, cleanup, render } from "@testing-library/react"
import { useRef } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"

import { useReveal } from "./use-reveal"

type RevealCallback = (
  entries: IntersectionObserverEntry[],
  observer: FakeIntersectionObserver
) => void

/** Records what is observed, and lets a test say what has scrolled into view. */
class FakeIntersectionObserver {
  static instances: FakeIntersectionObserver[] = []
  observed = new Set<Element>()
  callback: RevealCallback

  constructor(callback: RevealCallback) {
    this.callback = callback
    FakeIntersectionObserver.instances.push(this)
  }

  observe(target: Element) {
    this.observed.add(target)
  }

  unobserve(target: Element) {
    this.observed.delete(target)
  }

  disconnect() {
    this.observed.clear()
  }

  scrollIntoView(target: Element) {
    const entry = { target, isIntersecting: true } as IntersectionObserverEntry
    this.callback([entry], this)
  }
}

function Page({ late }: { late?: boolean }) {
  const root = useRef<HTMLDivElement>(null)
  useReveal(root)
  return (
    <div ref={root} data-testid="page">
      <p data-reveal data-testid="first" />
      {late && <p data-reveal data-testid="late" />}
    </div>
  )
}

function stubMotion(reduced: boolean) {
  vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver)
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: reduced && query.includes("reduce"),
  }))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  FakeIntersectionObserver.instances = []
})

describe("useReveal", () => {
  it("hides nothing until it runs, then reveals each element once in view", () => {
    stubMotion(false)
    const view = render(<Page />)
    const page = view.getByTestId("page")
    const first = view.getByTestId("first")
    const observer = FakeIntersectionObserver.instances[0]

    expect(page.dataset.motion).toBe("ready")
    expect(first.hasAttribute("data-revealed")).toBe(false)

    act(() => observer?.scrollIntoView(first))
    expect(first.hasAttribute("data-revealed")).toBe(true)
    expect(observer?.observed.has(first)).toBe(false)
  })

  it("watches elements that render later", async () => {
    stubMotion(false)
    const view = render(<Page />)
    view.rerender(<Page late />)
    const late = view.getByTestId("late")
    await vi.waitFor(() =>
      expect(FakeIntersectionObserver.instances[0]?.observed.has(late)).toBe(
        true
      )
    )
  })

  it("leaves everything visible with reduced motion", () => {
    stubMotion(true)
    const view = render(<Page />)
    expect(view.getByTestId("page").dataset.motion).toBeUndefined()
    expect(FakeIntersectionObserver.instances).toEqual([])
  })
})
