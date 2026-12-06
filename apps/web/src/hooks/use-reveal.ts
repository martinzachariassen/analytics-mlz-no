import { type RefObject, useEffect } from "react"

const REDUCED_MOTION = "(prefers-reduced-motion: reduce)"
// Reveal a little before the element reaches the bottom edge, so it is moving as it arrives.
const REVEAL_MARGIN = "0px 0px -8% 0px"
const REVEALABLE = "[data-reveal]:not([data-revealed])"

/**
 * Reveals every `[data-reveal]` inside `root` once it scrolls into view, by setting
 * `data-revealed` (index.css animates it). The hidden start state depends on
 * `data-motion="ready"`, which is set only once the observer runs, so without a script, without
 * IntersectionObserver or with reduced motion everything is simply visible.
 */
export function useReveal(root: RefObject<HTMLElement | null>) {
  useEffect(() => {
    const element = root.current
    if (!element) return
    if (typeof IntersectionObserver === "undefined") return
    if (window.matchMedia(REDUCED_MOTION).matches) return

    const observer = new IntersectionObserver(revealVisible, {
      rootMargin: REVEAL_MARGIN,
    })
    const observeAll = () => {
      for (const target of element.querySelectorAll(REVEALABLE)) {
        observer.observe(target)
      }
    }
    observeAll()
    // Sections that render later, such as links that wait for the server's configuration,
    // must not stay hidden.
    const mutations = new MutationObserver(observeAll)
    mutations.observe(element, { childList: true, subtree: true })
    element.dataset.motion = "ready"

    return () => {
      observer.disconnect()
      mutations.disconnect()
      delete element.dataset.motion
    }
  }, [root])
}

function revealVisible(
  entries: IntersectionObserverEntry[],
  observer: IntersectionObserver
) {
  for (const entry of entries) {
    if (!entry.isIntersecting) continue
    entry.target.setAttribute("data-revealed", "")
    observer.unobserve(entry.target)
  }
}
