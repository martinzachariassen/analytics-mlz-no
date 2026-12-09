import {
  MutationCache,
  QueryCache,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query"
import { lazy, StrictMode, Suspense } from "react"
import { createRoot } from "react-dom/client"
import { createBrowserRouter, Navigate, RouterProvider } from "react-router"

import "./index.css"
import { ThemeProvider } from "@/components/theme-provider"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import { ApiError, shouldRetry } from "@/lib/api"
import { hasLandingPage } from "@/lib/landing-page"
import { ErrorPage } from "@/routes/error-page"
import { SignInPage } from "@/routes/sign-in"

// The signed-in app is not needed to show the landing page or the sign-in form.
const AppLayout = lazy(() =>
  import("@/routes/app-layout").then((m) => ({ default: m.AppLayout }))
)
const SitesPage = lazy(() =>
  import("@/routes/sites").then((m) => ({ default: m.SitesPage }))
)
// Without a landing page, / is the sign-in form and the app comes next: fetch it alongside
// the form instead of after it.
if (!hasLandingPage()) {
  void import("@/routes/app-layout")
  void import("@/routes/sites")
}
// Most self-hosted servers have no landing page, and a signed-in user never sees it.
const HomePage = lazy(() =>
  import("@/routes/home").then((m) => ({ default: m.HomePage }))
)
// Charts (Recharts) are the bulk of the bundle; load them only when needed.
const SiteLayout = lazy(() =>
  import("@/routes/site/layout").then((m) => ({ default: m.SiteLayout }))
)
const OverviewPage = lazy(() =>
  import("@/routes/site/overview").then((m) => ({ default: m.OverviewPage }))
)
const RealtimePage = lazy(() =>
  import("@/routes/site/realtime").then((m) => ({ default: m.RealtimePage }))
)
const ReportPage = lazy(() =>
  import("@/routes/site/report").then((m) => ({ default: m.ReportPage }))
)
const EventsPage = lazy(() =>
  import("@/routes/site/report").then((m) => ({ default: m.EventsPage }))
)
const SettingsPage = lazy(() =>
  import("@/routes/settings").then((m) => ({ default: m.SettingsPage }))
)

// A 401 anywhere means the session ended: re-check who we are, which redirects home.
// Not for the "me" query itself: re-checking it on its own 401 would loop forever,
// and the page would never leave its loading state.
function onUnauthorized(err: unknown, key?: unknown) {
  if (err instanceof ApiError && err.status === 401 && key !== "me") {
    void queryClient.invalidateQueries({ queryKey: ["me"] })
  }
}

const queryClient: QueryClient = new QueryClient({
  queryCache: new QueryCache({
    onError: (err, query) => onUnauthorized(err, query.queryKey[0]),
  }),
  mutationCache: new MutationCache({
    onError: (err) => onUnauthorized(err),
  }),
  defaultOptions: {
    queries: {
      staleTime: 30_000,
      // The API is same-origin (often localhost). Don't pause requests when the browser
      // thinks it is offline (VPNs, extensions); just try, and show an error if it fails.
      networkMode: "always",
      retry: shouldRetry,
    },
  },
})

const router = createBrowserRouter([
  // Public: what this is, and sign-in. Signed-in visitors go on to /sites.
  {
    path: "/",
    element: hasLandingPage() ? (
      <Suspense>
        <HomePage />
      </Suspense>
    ) : (
      <SignInPage />
    ),
    errorElement: <ErrorPage />,
  },
  // Always the plain sign-in page, also when / is the landing page: an address to bookmark.
  { path: "/login", element: <SignInPage />, errorElement: <ErrorPage /> },
  {
    element: (
      <Suspense>
        <AppLayout />
      </Suspense>
    ),
    errorElement: <ErrorPage />,
    children: [
      { path: "/sites", element: <SitesPage /> },
      {
        path: "/sites/:id",
        element: <SiteLayout />,
        children: [
          { index: true, element: <OverviewPage /> },
          { path: "realtime", element: <RealtimePage /> },
          { path: "pages", element: <ReportPage key="pages" report="pages" /> },
          {
            path: "sources",
            element: <ReportPage key="sources" report="sources" />,
          },
          {
            path: "locations",
            element: <ReportPage key="locations" report="locations" />,
          },
          {
            path: "devices",
            element: <ReportPage key="devices" report="devices" />,
          },
          { path: "events", element: <EventsPage /> },
          { path: "settings", element: <SettingsPage /> },
        ],
      },
      { path: "*", element: <Navigate to="/sites" replace /> },
    ],
  },
])

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <ThemeProvider>
      <QueryClientProvider client={queryClient}>
        <TooltipProvider>
          <RouterProvider router={router} />
          <Toaster />
        </TooltipProvider>
      </QueryClientProvider>
    </ThemeProvider>
  </StrictMode>
)
