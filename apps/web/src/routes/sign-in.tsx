import { ArrowRight } from "lucide-react"
import { Navigate } from "react-router"

import { Wordmark } from "@/components/brand-mark"
import { GitHubIcon } from "@/components/github-icon"
import { Button } from "@/components/ui/button"
import { useTitle } from "@/lib/use-title"

import { REPO } from "./home/links"
import { DevLoginNote, SignInStatus, useSignInOptions } from "./home/sign-in"

/** The page at / without a landing page (LANDING_PAGE): sign-in and nothing else. */
export function SignInPage() {
  const signIn = useSignInOptions()
  useTitle("Sign in")

  if (signIn.signedIn) return <Navigate to="/sites" replace />

  const { github, dev, loginURL } = signIn
  return (
    <div className="flex min-h-svh flex-col bg-bg text-fg">
      {/* Firebase Hosting sends no X-Robots-Tag for /, which can be the landing page. */}
      <meta name="robots" content="noindex, nofollow" />
      <main className="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center gap-6 px-4 py-12">
        <Wordmark />
        <h1 className="text-xl font-medium">Sign in</h1>
        <div className="flex flex-col items-start gap-3">
          <SignInStatus options={signIn} />
          {dev && (
            <Button asChild size="lg">
              <a href={loginURL("dev")}>
                Open demo dashboard
                <ArrowRight />
              </a>
            </Button>
          )}
          {github && (
            <Button asChild size="lg">
              {/* Full page navigation: the server redirects to GitHub. */}
              <a href={loginURL("github")}>
                <GitHubIcon />
                Sign in with GitHub
              </a>
            </Button>
          )}
          {dev && <DevLoginNote />}
        </div>
      </main>
      <footer className="flex flex-wrap justify-center gap-x-5 gap-y-1 px-4 py-6 text-xs text-fg-muted">
        <a href={REPO} className="hover:underline">
          mlz analytics on GitHub
        </a>
        <span>IP geolocation by DB-IP (CC BY 4.0)</span>
      </footer>
    </div>
  )
}
