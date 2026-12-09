// @vitest-environment happy-dom
import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, describe, expect, it } from "vitest"

import { Delta } from "@/components/delta"

afterEach(cleanup)

describe("Delta", () => {
  it("shows an arrow and a signed percent for a real change", () => {
    const { container } = render(<Delta current={120} previous={100} />)
    expect(screen.getByText("+20%")).toBeTruthy()
    expect(container.querySelector("svg")).not.toBeNull()
  })

  it("shows no arrow when the change rounds to 0%", () => {
    const { container } = render(<Delta current={199} previous={200} />)
    expect(screen.getByText("0%")).toBeTruthy()
    expect(container.querySelector("svg")).toBeNull()
    expect(screen.getByTitle("No change")).toBeTruthy()
  })

  it("says new when there was nothing before", () => {
    render(<Delta current={5} previous={0} />)
    expect(screen.getByText("new")).toBeTruthy()
  })
})
