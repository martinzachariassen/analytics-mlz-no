import { useQuery } from "@tanstack/react-query"
import { Suspense, useCallback, useEffect, useState } from "react"
import { Navigate, Outlet, useLocation } from "react-router"

import { AppSidebar } from "@/components/app-sidebar"
import { CommandMenu } from "@/components/command-menu"
import { ErrorNote } from "@/components/error-note"
import { PageHeader } from "@/components/page-header"
import { ShortcutsDialog, useShortcutsKey } from "@/components/shortcuts-dialog"
import { SidebarInset, SidebarProvider } from "@/components/ui/sidebar"
import { Skeleton } from "@/components/ui/skeleton"
import { ApiError, api } from "@/lib/api"
import { useMe } from "@/lib/queries"
import { loadTracker, trackPageview } from "@/lib/tracking"
import { DOCS, REPO } from "@/routes/home/links"

/**
 * Authenticated shell: a collapsible sidebar (sites and views) next to the
 * page. Sends visitors without a session to the home page.
 */
/**
 * Counts page views on the public demo, one per route. Its own component so the signed-in
 * dashboard, which never renders it, cannot load the script.
 */
function DemoTracking() {
  const { pathname } = useLocation()
  const config = useQuery({
    queryKey: ["auth-config"],
    queryFn: api.authConfig,
  })
  const tracking = config.data?.tracking

  useEffect(() => {
    if (!tracking) return
    loadTracker(tracking)
    trackPageview(pathname)
  }, [tracking, pathname])

  return null
}

/** Says what the demo is, and leads to the project, the only thing a visitor can do next. */
function DemoBanner() {
  return (
    <div className="border-b px-4 py-1 text-center text-[11px] text-fg-muted">
      Live demo of{" "}
      <a
        href={REPO}
        data-mlz-event="demo-exit"
        data-mlz-event-position="banner-project"
        className="font-medium text-accent-deep hover:underline"
      >
        mlz analytics
      </a>{" "}
      · made-up sites and numbers, read-only ·{" "}
      <a
        href={`${DOCS}/self-hosting.md`}
        data-mlz-event="demo-exit"
        data-mlz-event-position="banner-self-host"
        className="font-medium text-accent-deep hover:underline"
      >
        Self-host it
      </a>
    </div>
  )
}

export function AppLayout() {
  const location = useLocation()
  const me = useMe()
  const [search, setSearch] = useState(false)
  const [shortcuts, setShortcuts] = useState(false)
  const openShortcuts = useCallback(() => setShortcuts(true), [])
  useShortcutsKey(openShortcuts)

  if (me.isPending) {
    return (
      <div className="flex min-h-svh">
        <div className="w-64 border-r max-md:hidden" />
        <div className="flex-1 p-6">
          <Skeleton className="h-6 w-32" />
        </div>
      </div>
    )
  }
  if (me.error instanceof ApiError && me.error.status === 401) {
    // Keep ?auth_error=… from a failed OAuth callback so the home page can show it.
    return <Navigate to={`/${location.search}`} replace />
  }
  // A failed background re-check (window focus) keeps the signed-in user: only a first load
  // that failed replaces the app with an error.
  if (!me.data) {
    return (
      <ErrorNote
        queries={[me]}
        title="Could not reach the server"
        className="p-6"
      />
    )
  }

  const dev = me.data.provider === "dev"
  const demo = me.data.demo === true
  return (
    <SidebarProvider>
      <AppSidebar
        user={me.data}
        onSearch={() => setSearch(true)}
        onShortcuts={openShortcuts}
      />
      <SidebarInset className="min-w-0 bg-bg">
        {dev && (
          <div className="border-b py-1 text-center text-[11px] text-fg-muted">
            Local development · demo data, automatic sign-in
          </div>
        )}
        {demo && <DemoTracking />}
        {demo && <DemoBanner />}
        <Suspense
          fallback={
            <>
              <PageHeader title={<span className="sr-only">Loading</span>} />
              <Skeleton className="m-6 h-96" />
            </>
          }
        >
          <Outlet />
        </Suspense>
      </SidebarInset>
      <CommandMenu
        open={search}
        onOpenChange={setSearch}
        onShortcuts={openShortcuts}
      />
      <ShortcutsDialog open={shortcuts} onOpenChange={setShortcuts} />
    </SidebarProvider>
  )
}
