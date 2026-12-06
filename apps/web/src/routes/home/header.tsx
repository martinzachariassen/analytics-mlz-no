import { Menu, Moon, Sun } from "lucide-react"
import { useEffect, useState } from "react"
import { flushSync } from "react-dom"
import { Link } from "react-router"

import { Wordmark } from "@/components/brand-mark"
import { GitHubIcon } from "@/components/github-icon"
import { useTheme } from "@/components/theme-provider"
import { Button } from "@/components/ui/button"
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet"

import { REPO } from "./links"
import type { SignInOptions } from "./sign-in"

const SECTIONS = [
  { href: "#how-it-works", label: "How it works" },
  { href: "#self-host", label: "Self-host", event: "self-host" },
  { href: "#faq", label: "FAQ" },
]

// How far the page scrolls before the header gets its background and border.
const SCROLLED_AFTER_PX = 8
const REDUCED_MOTION = "(prefers-reduced-motion: reduce)"

export function Header({ signIn }: { signIn: SignInOptions }) {
  const { github, dev, loginURL, demoURL } = signIn
  const preferredProvider = dev ? "dev" : "github"
  const scrolled = useScrolled()
  // With a demo, visitors are the audience: sign-in moves to the footer.
  const showSignIn = (dev || github) && !demoURL

  return (
    <header
      className={`sticky top-0 z-40 border-b transition-[background-color,border-color] duration-(--motion-base) ${scrolled ? "border-border bg-background/85 backdrop-blur-md" : "border-transparent"}`}
    >
      <div className="mx-auto flex w-full max-w-[1200px] items-center justify-between px-4 py-4 sm:px-8">
        <Link to="/">
          <Wordmark />
        </Link>
        <nav
          aria-label="Main"
          className="flex items-center gap-4 text-sm sm:gap-6"
        >
          {dev && (
            <span className="eyebrow max-sm:hidden">Local development</span>
          )}
          {SECTIONS.map((section) => (
            <a
              key={section.href}
              href={section.href}
              data-mlz-event={section.event}
              data-mlz-event-position={section.event && "header"}
              className="link text-fg-secondary max-md:hidden"
            >
              {section.label}
            </a>
          ))}
          {demoURL && (
            <a
              href={demoURL}
              data-mlz-event="demo-open"
              data-mlz-event-position="header"
              className="link font-medium text-fg"
            >
              Live demo
            </a>
          )}
          <a
            href={REPO}
            aria-label="Source code on GitHub"
            className="text-fg-secondary transition-colors duration-(--motion-fast) hover:text-fg max-sm:hidden [&_svg]:size-5"
          >
            <GitHubIcon />
          </a>
          <ThemeToggle />
          {showSignIn && (
            <a
              href={loginURL(preferredProvider)}
              data-mlz-event="sign-in"
              data-mlz-event-position="header"
              className="link text-fg-secondary"
            >
              Sign in
            </a>
          )}
          <MobileMenu />
        </nav>
      </div>
    </header>
  )
}

function useScrolled(): boolean {
  const [scrolled, setScrolled] = useState(false)
  useEffect(() => {
    const update = () => setScrolled(window.scrollY > SCROLLED_AFTER_PX)
    update()
    window.addEventListener("scroll", update, { passive: true })
    return () => window.removeEventListener("scroll", update)
  }, [])
  return scrolled
}

/** The section links, which do not fit the header on a phone. */
function MobileMenu() {
  return (
    <Sheet>
      <SheetTrigger asChild>
        <Button
          size="icon-sm"
          variant="ghost"
          aria-label="Open menu"
          className="text-fg-secondary hover:text-fg md:hidden"
        >
          <Menu />
        </Button>
      </SheetTrigger>
      <SheetContent side="right" className="landing gap-0 bg-background">
        <SheetHeader>
          <SheetTitle>Menu</SheetTitle>
          <SheetDescription className="sr-only">
            Sections of this page
          </SheetDescription>
        </SheetHeader>
        <nav aria-label="Sections" className="flex flex-col px-4">
          {SECTIONS.map((section) => (
            <SheetClose asChild key={section.href}>
              <a
                href={section.href}
                data-mlz-event={section.event}
                data-mlz-event-position={section.event && "menu"}
                className="border-b py-3 text-base text-fg"
              >
                {section.label}
              </a>
            </SheetClose>
          ))}
          <a href={REPO} className="py-3 text-base text-fg">
            GitHub
          </a>
        </nav>
      </SheetContent>
    </Sheet>
  )
}

/** The landing page has no user menu, so the theme switch sits in its header. */
function ThemeToggle() {
  const { resolvedTheme, toggleTheme } = useTheme()
  const dark = resolvedTheme === "dark"

  // A cross-fade where the browser can do it; elsewhere the theme changes at once.
  const switchTheme = () => {
    const reduced = window.matchMedia(REDUCED_MOTION).matches
    if (!document.startViewTransition || reduced) {
      toggleTheme()
      return
    }
    document.startViewTransition(() => flushSync(toggleTheme))
  }

  return (
    <Button
      size="icon-sm"
      variant="ghost"
      onClick={switchTheme}
      aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
      title={dark ? "Light mode (D)" : "Dark mode (D)"}
      className="text-fg-secondary hover:text-fg"
    >
      {dark ? <Sun /> : <Moon />}
    </Button>
  )
}
