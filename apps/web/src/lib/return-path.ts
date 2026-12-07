const KEY = "mlz_return_path"

/**
 * Remembers the dashboard page that asked for sign-in. In sessionStorage because it must survive
 * the trip to GitHub, and only this tab should follow it.
 */
export function rememberReturnPath(path: string) {
  try {
    sessionStorage.setItem(KEY, path)
  } catch {
    // storage unavailable: sign-in ends at the list of sites
  }
}

/** The remembered page, or the list of sites. */
export function returnPath(): string {
  try {
    const path = sessionStorage.getItem(KEY)
    if (path?.startsWith("/sites/")) return path
  } catch {
    // storage unavailable
  }
  return "/sites"
}

export function forgetReturnPath() {
  try {
    sessionStorage.removeItem(KEY)
  } catch {
    // storage unavailable
  }
}
