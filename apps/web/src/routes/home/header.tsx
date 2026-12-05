import { Moon, Sun } from "lucide-react"
import { Link } from "react-router"

import { Wordmark } from "@/components/brand-mark"
import { GitHubIcon } from "@/components/github-icon"
import { useTheme } from "@/components/theme-provider"
import { Button } from "@/components/ui/button"

import { REPO } from "./links"
import type { SignInOptions } from "./sign-in"

export function Header({ signIn }: { signIn: SignInOptions }) {
  const { github, dev, loginURL, demoURL } = signIn
  const preferredProvider = dev ? "dev" : "github"

  return (
    <header className="mx-auto flex w-full max-w-[1200px] items-center justify-between px-4 pt-7 pb-4 sm:px-8">
      <Link to="/">
        <Wordmark />
      </Link>
      <nav
        aria-label="Main"
        className="flex items-center gap-4 text-sm sm:gap-5"
      >
        {dev && (
          <span className="eyebrow max-sm:hidden">Local development</span>
        )}
        <a
          href="#how-it-works"
          className="text-fg-secondary hover:text-fg max-md:hidden"
        >
          How it works
        </a>
        <a
          href="#self-host"
          data-mlz-event="self-host"
          data-mlz-event-position="header"
          className="text-fg-secondary hover:text-fg max-md:hidden"
        >
          Self-host
        </a>
        {demoURL && (
          <a
            href={demoURL}
            data-mlz-event="demo-open"
            data-mlz-event-position="header"
            className="font-medium text-fg hover:text-accent-deep"
          >
            Live demo
          </a>
        )}
        <a
          href={REPO}
          aria-label="Source code on GitHub"
          className="text-fg-secondary hover:text-fg [&_svg]:size-5"
        >
          <GitHubIcon />
        </a>
        <ThemeToggle />
        {(dev || github) && (
          <a
            href={loginURL(preferredProvider)}
            data-mlz-event="sign-in"
            data-mlz-event-position="header"
            className="text-fg-secondary hover:text-fg"
          >
            Sign in
          </a>
        )}
      </nav>
    </header>
  )
}

/** The landing page has no user menu, so the theme switch sits in its header. */
function ThemeToggle() {
  const { resolvedTheme, toggleTheme } = useTheme()
  const dark = resolvedTheme === "dark"
  return (
    <Button
      size="icon-sm"
      variant="ghost"
      onClick={toggleTheme}
      aria-label={dark ? "Switch to light mode" : "Switch to dark mode"}
      title={dark ? "Light mode (D)" : "Dark mode (D)"}
      className="text-fg-secondary hover:text-fg"
    >
      {dark ? <Sun /> : <Moon />}
    </Button>
  )
}
