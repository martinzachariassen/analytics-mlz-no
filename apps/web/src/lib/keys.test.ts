// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest"

import { isTyping } from "@/lib/keys"

afterEach(() => {
  document.body.innerHTML = ""
})

describe("isTyping", () => {
  it.each([
    ["a dialog", '<div role="dialog"><button>x</button></div>'],
    ["an alert dialog", '<div role="alertdialog"><button>x</button></div>'],
    ["a menu", '<div role="menu"><button>x</button></div>'],
    ["a listbox", '<div role="listbox"><button>x</button></div>'],
  ])("is true inside %s", (_, html) => {
    document.body.innerHTML = html
    const target = document.querySelector("button")!
    const event = new KeyboardEvent("keydown")
    Object.defineProperty(event, "target", { value: target })
    expect(isTyping(event)).toBe(true)
  })

  it("is false on a plain button", () => {
    document.body.innerHTML = "<button>x</button>"
    const event = new KeyboardEvent("keydown")
    Object.defineProperty(event, "target", {
      value: document.querySelector("button"),
    })
    expect(isTyping(event)).toBe(false)
  })
})
