import { flushSync } from "react-dom"

const REDUCED_MOTION = "(prefers-reduced-motion: reduce)"

/**
 * Runs a React state change as a cross-fade where the browser can do it (index.css sets the
 * duration); elsewhere, and with reduced motion, it happens at once.
 */
export function withCrossFade(change: () => void) {
  const reduced = window.matchMedia(REDUCED_MOTION).matches
  if (!document.startViewTransition || reduced) {
    change()
    return
  }
  // The new state must be on screen when the callback returns, or the fade has nothing to show.
  document.startViewTransition(() => flushSync(change))
}
