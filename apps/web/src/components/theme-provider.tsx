import * as React from "react"
import { withCrossFade } from "@/lib/cross-fade"
import { isTyping } from "@/lib/keys"
import { hasLandingPage } from "@/lib/landing-page"

type Theme = "dark" | "light" | "system"
type ResolvedTheme = "dark" | "light"
/** Which page's colours the browser's toolbar takes. */
type Palette = "dashboard" | "landing"

type ThemeProviderProps = {
  children: React.ReactNode
  defaultTheme?: Theme
  storageKey?: string
  disableTransitionOnChange?: boolean
}

type ThemeProviderState = {
  theme: Theme
  resolvedTheme: ResolvedTheme
  setTheme: (theme: Theme) => void
  /** Switches between dark and light; "system" flips whatever the system shows now. */
  toggleTheme: () => void
  setPalette: (palette: Palette) => void
}

const COLOR_SCHEME_QUERY = "(prefers-color-scheme: dark)"
const THEME_VALUES: Theme[] = ["dark", "light", "system"]
// The --bg of each palette in index.css. index.html starts with the landing page's, where most
// visits begin, and must match it.
const THEME_COLOR: Record<Palette, Record<ResolvedTheme, string>> = {
  dashboard: { dark: "#0c0d10", light: "#f9fafc" },
  landing: { dark: "#121214", light: "#f4f2ee" },
}

// localStorage throws in some private windows and sandboxed frames; the theme still works then.
function readStored(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function writeStored(key: string, value: string) {
  try {
    localStorage.setItem(key, value)
  } catch {}
}

const ThemeProviderContext = React.createContext<
  ThemeProviderState | undefined
>(undefined)

function isTheme(value: string | null): value is Theme {
  if (value === null) {
    return false
  }

  return THEME_VALUES.includes(value as Theme)
}

function getSystemTheme(): ResolvedTheme {
  if (window.matchMedia(COLOR_SCHEME_QUERY).matches) {
    return "dark"
  }

  return "light"
}

const opposite = (current: Theme): ResolvedTheme =>
  (current === "system" ? getSystemTheme() : current) === "dark"
    ? "light"
    : "dark"

function disableTransitionsTemporarily() {
  const style = document.createElement("style")
  style.appendChild(
    document.createTextNode(
      "*,*::before,*::after{-webkit-transition:none!important;transition:none!important}"
    )
  )
  document.head.appendChild(style)

  return () => {
    window.getComputedStyle(document.body)
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        style.remove()
      })
    })
  }
}

export function ThemeProvider({
  children,
  defaultTheme = "dark",
  storageKey = "theme",
  disableTransitionOnChange = true,
  ...props
}: ThemeProviderProps) {
  const [theme, setThemeState] = React.useState<Theme>(() => {
    const storedTheme = readStored(storageKey)
    if (isTheme(storedTheme)) {
      return storedTheme
    }

    return defaultTheme
  })

  const setTheme = React.useCallback(
    (nextTheme: Theme) => {
      writeStored(storageKey, nextTheme)
      setThemeState(nextTheme)
    },
    [storageKey]
  )

  const toggleTheme = React.useCallback(() => {
    setThemeState((currentTheme) => {
      const nextTheme = opposite(currentTheme)
      writeStored(storageKey, nextTheme)
      return nextTheme
    })
  }, [storageKey])

  const [systemTheme, setSystemTheme] =
    React.useState<ResolvedTheme>(getSystemTheme)

  const applyTheme = React.useCallback(
    (nextTheme: Theme) => {
      const root = document.documentElement
      const resolvedTheme =
        nextTheme === "system" ? getSystemTheme() : nextTheme
      const restoreTransitions = disableTransitionOnChange
        ? disableTransitionsTemporarily()
        : null

      // The mlz brand keys dark mode off data-theme (see index.html).
      root.setAttribute("data-theme", resolvedTheme)

      if (restoreTransitions) {
        restoreTransitions()
      }
    },
    [disableTransitionOnChange]
  )

  React.useEffect(() => {
    applyTheme(theme)

    if (theme !== "system") {
      return undefined
    }

    setSystemTheme(getSystemTheme())
    const mediaQuery = window.matchMedia(COLOR_SCHEME_QUERY)
    const handleChange = () => {
      setSystemTheme(getSystemTheme())
      applyTheme("system")
    }

    mediaQuery.addEventListener("change", handleChange)

    return () => {
      mediaQuery.removeEventListener("change", handleChange)
    }
  }, [theme, applyTheme])

  // The landing page is at /. Starting with its palette there keeps the toolbar from showing the
  // dashboard's colour for a frame before the page asks for its own.
  const [palette, setPalette] = React.useState<Palette>(() =>
    window.location.pathname === "/" && hasLandingPage()
      ? "landing"
      : "dashboard"
  )
  const resolvedTheme = theme === "system" ? systemTheme : theme

  React.useEffect(() => {
    for (const meta of document.querySelectorAll('meta[name="theme-color"]')) {
      meta.setAttribute("content", THEME_COLOR[palette][resolvedTheme])
    }
  }, [palette, resolvedTheme])

  React.useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.repeat) {
        return
      }

      if (event.metaKey || event.ctrlKey || event.altKey) {
        return
      }

      if (isTyping(event)) {
        return
      }

      if (event.key.toLowerCase() !== "d") {
        return
      }

      withCrossFade(toggleTheme)
    }

    window.addEventListener("keydown", handleKeyDown)

    return () => {
      window.removeEventListener("keydown", handleKeyDown)
    }
  }, [toggleTheme])

  React.useEffect(() => {
    const handleStorageChange = (event: StorageEvent) => {
      if (event.storageArea !== localStorage) {
        return
      }

      if (event.key !== storageKey) {
        return
      }

      if (isTheme(event.newValue)) {
        setThemeState(event.newValue)
        return
      }

      setThemeState(defaultTheme)
    }

    window.addEventListener("storage", handleStorageChange)

    return () => {
      window.removeEventListener("storage", handleStorageChange)
    }
  }, [defaultTheme, storageKey])

  const value = React.useMemo(
    () => ({
      theme,
      resolvedTheme,
      setTheme,
      toggleTheme,
      setPalette,
    }),
    [theme, resolvedTheme, setTheme, toggleTheme]
  )

  return (
    <ThemeProviderContext.Provider {...props} value={value}>
      {children}
    </ThemeProviderContext.Provider>
  )
}

export const useTheme = () => {
  const context = React.useContext(ThemeProviderContext)

  if (context === undefined) {
    throw new Error("useTheme must be used within a ThemeProvider")
  }

  return context
}

/** Gives the browser's toolbar the landing page's colours while the calling page is shown. */
export function useLandingThemeColor() {
  const { setPalette } = useTheme()

  React.useEffect(() => {
    setPalette("landing")
    return () => setPalette("dashboard")
  }, [setPalette])
}
