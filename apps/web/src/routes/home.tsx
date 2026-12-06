import { useQuery } from "@tanstack/react-query"
import { useEffect, useRef } from "react"
import { Navigate } from "react-router"

import { useReveal } from "@/hooks/use-reveal"
import { ApiError, api } from "@/lib/api"
import { loadTracker, trackPageview } from "@/lib/tracking"

import { ClosingCall } from "./home/closing-call"
import { CountingVisitors } from "./home/counting-visitors"
import { DashboardQuestions } from "./home/dashboard-questions"
import { Faq } from "./home/faq"
import { Footer } from "./home/footer"
import { Header } from "./home/header"
import { Hero } from "./home/hero"
import { HowItWorks } from "./home/how-it-works"
import { Limits } from "./home/limits"
import { SelfHost } from "./home/self-host"
import { useSignInOptions } from "./home/sign-in"
import { WhatIsStored } from "./home/what-is-stored"

/**
 * Public home page: what this is, how it counts, and how to sign in. It renders immediately,
 * without waiting for the session check; signed-in visitors go on to their sites.
 */
export function HomePage() {
  const me = useQuery({ queryKey: ["me"], queryFn: api.me, retry: false })
  const signIn = useSignInOptions()
  // Only a visitor the server has said is not signed in is counted: a signed-in user is on
  // their way to the dashboard, and a failed check proves nothing.
  const signedOut = me.error instanceof ApiError && me.error.status === 401
  const tracking = signIn.tracking
  const page = useRef<HTMLDivElement>(null)
  useReveal(page)

  useEffect(() => {
    if (!signedOut || !tracking) return
    loadTracker(tracking)
    trackPageview("/")
  }, [signedOut, tracking])

  if (me.isSuccess) return <Navigate to="/sites" replace />

  return (
    <div
      ref={page}
      className="landing relative isolate flex min-h-svh flex-col overflow-x-clip bg-background text-fg"
    >
      {/* Sized to sit behind the header and hero only. */}
      <div
        aria-hidden
        className="landing-grid absolute inset-x-0 top-0 -z-10 h-[960px]"
      />
      <Header signIn={signIn} />
      <main className="flex-1">
        <Hero signIn={signIn} />
        <HowItWorks />
        <CountingVisitors />
        <WhatIsStored />
        <DashboardQuestions demoURL={signIn.demoURL} />
        <SelfHost />
        <section className="border-t">
          <div className="mx-auto grid max-w-[1200px] gap-20 px-4 py-20 sm:px-8 lg:grid-cols-2 lg:gap-16 lg:py-24">
            <Limits />
            <Faq />
          </div>
        </section>
        <ClosingCall demoURL={signIn.demoURL} />
      </main>
      <Footer signIn={signIn} />
    </div>
  )
}
