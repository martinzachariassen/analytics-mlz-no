import { useQuery } from "@tanstack/react-query"
import { ArrowRight, CircleAlert } from "lucide-react"
import { useSearchParams } from "react-router"

import { GitHubIcon } from "@/components/github-icon"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { api } from "@/lib/api"
import type { Tracking } from "@/lib/tracking"

const SIGN_IN_FAILED = "Sign-in failed. Please try again."

// Error codes set by the server's OAuth callback (?auth_error=…).
const AUTH_ERRORS = new Map<string, string>([
  [
    "not_allowed",
    "This GitHub account is not allowed to sign in. Ask the owner to add you to ALLOWED_GITHUB_USERS (as username:id the first time).",
  ],
  [
    "conflict",
    "This GitHub username is already linked to a different account.",
  ],
  ["denied", "Sign-in was cancelled."],
  ["state", "The sign-in link expired. Please try again."],
  ["failed", SIGN_IN_FAILED],
])

export type SignInOptions = {
  isPending: boolean
  isError: boolean
  isSuccess: boolean
  github: boolean
  /** Local development (DEV_LOGIN=1): one click, no account needed. */
  dev: boolean
  loginURL: (provider: string) => string
  /** The public demo, when the server names one (DEMO_URL). */
  demoURL?: string
  tracking?: Tracking
  /** Undefined until the server has answered. */
  signedIn?: boolean
}

export function useSignInOptions(): SignInOptions {
  const config = useQuery({
    queryKey: ["auth-config"],
    queryFn: api.authConfig,
  })
  const providers = config.data?.providers ?? []
  const publicURL = config.data?.public_url ?? ""

  // Absolute on PUBLIC_URL: the OAuth callback only works on that host, and the dashboard is
  // also served on others (the tracker alias, the web.app address).
  const loginURL = (provider: string) =>
    `${publicURL}/api/auth/${provider}/login`

  return {
    isPending: config.isPending,
    isError: config.isError,
    isSuccess: config.isSuccess,
    github: providers.includes("github"),
    dev: providers.includes("dev"),
    loginURL,
    demoURL: config.data?.demo_url,
    tracking: config.data?.tracking,
    signedIn: config.data?.signed_in,
  }
}

function authErrorMessage(code: string): string {
  return AUTH_ERRORS.get(code) ?? SIGN_IN_FAILED
}

/** Why sign-in failed or is not possible, and a placeholder until the server has answered. */
export function SignInStatus({ options }: { options: SignInOptions }) {
  const [params] = useSearchParams()
  const authError = params.get("auth_error")
  const { github, dev } = options
  const noProviderConfigured = options.isSuccess && !github && !dev

  return (
    <>
      {authError && (
        <Alert variant="destructive">
          <CircleAlert />
          <AlertTitle>Could not sign in</AlertTitle>
          <AlertDescription>{authErrorMessage(authError)}</AlertDescription>
        </Alert>
      )}
      {options.isPending && <Skeleton className="h-10 w-56" />}
      {options.isError && (
        <p className="text-sm text-destructive">
          Could not reach the server. Is it running?
        </p>
      )}
      {noProviderConfigured && (
        <Alert>
          <CircleAlert />
          <AlertTitle>Sign-in is not configured</AlertTitle>
          <AlertDescription>
            Set GITHUB_CLIENT_ID, GITHUB_CLIENT_SECRET and ALLOWED_GITHUB_USERS
            on the server.
          </AlertDescription>
        </Alert>
      )}
    </>
  )
}

export function SignIn({ options }: { options: SignInOptions }) {
  const { github, dev, loginURL, demoURL } = options
  // One main action. Locally the dev login is the demo, so the live demo stays in the header.
  const showLiveDemo = Boolean(demoURL) && !dev
  const showGitHub = github && !dev && !demoURL

  return (
    <div className="flex flex-col gap-3">
      <SignInStatus options={options} />
      <div className="flex flex-wrap gap-3">
        {dev && (
          <Button asChild size="lg">
            <a href={loginURL("dev")}>
              Open demo dashboard
              <ArrowRight className="button-arrow" />
            </a>
          </Button>
        )}
        {showLiveDemo && (
          <Button asChild size="lg">
            <a
              href={demoURL}
              data-mlz-event="demo-open"
              data-mlz-event-position="hero"
            >
              Try the live demo
              <ArrowRight className="button-arrow" />
            </a>
          </Button>
        )}
        {/* With a demo, the hero is for visitors: sign-in moves to the footer. */}
        {showGitHub && (
          <Button asChild size="lg">
            {/* Full page navigation: the server redirects to GitHub. */}
            <a
              href={loginURL("github")}
              data-mlz-event="sign-in"
              data-mlz-event-position="hero"
            >
              <GitHubIcon />
              Sign in with GitHub
            </a>
          </Button>
        )}
        <Button asChild size="lg" variant="outline">
          <a
            href="#self-host"
            data-mlz-event="self-host"
            data-mlz-event-position="hero"
          >
            Self-host it
          </a>
        </Button>
      </div>
      {showLiveDemo && (
        <p className="text-xs text-fg-muted">
          No sign-up. Two sample sites with a year of made-up traffic,
          read-only.
        </p>
      )}
      {dev && <DevLoginNote />}
    </div>
  )
}

export function DevLoginNote() {
  return (
    <p className="max-w-[52ch] text-xs leading-relaxed text-fg-muted">
      No account or password needed: you will be signed in as{" "}
      <span className="font-medium">dev</span>. This only works when the server
      runs with{" "}
      <code className="rounded-sm bg-accent px-1 py-0.5 font-mono">
        DEV_LOGIN=1
      </code>{" "}
      on localhost.
    </p>
  )
}
