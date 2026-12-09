import { useQueryClient } from "@tanstack/react-query"
import {
  Activity,
  ChevronsUpDown,
  CircleHelp,
  FileText,
  LayoutDashboard,
  LayoutGrid,
  LogOut,
  type LucideIcon,
  MapPin,
  Monitor,
  Moon,
  Plus,
  Search,
  Settings,
  Share2,
  Sun,
  Zap,
} from "lucide-react"
import { Link, useLocation, useNavigate, useParams } from "react-router"
import { toast } from "sonner"

import { BrandMark } from "@/components/brand-mark"
import { useTheme } from "@/components/theme-provider"
import { Avatar, AvatarFallback } from "@/components/ui/avatar"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Kbd } from "@/components/ui/kbd"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuBadge,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from "@/components/ui/sidebar"
import { api, type User } from "@/lib/api"
import { useDemo, useRealtime, useSites } from "@/lib/queries"
import { useScope } from "@/lib/use-scope"

export type View = { path: string; label: string; icon: LucideIcon }

/** The views of a site, in sidebar order. Paths are relative to /sites/:id. */
export const VIEWS: View[] = [
  { path: "", label: "Overview", icon: LayoutDashboard },
  { path: "realtime", label: "Realtime", icon: Activity },
  { path: "pages", label: "Pages", icon: FileText },
  { path: "sources", label: "Sources", icon: Share2 },
  { path: "locations", label: "Locations", icon: MapPin },
  { path: "devices", label: "Devices", icon: Monitor },
  { path: "events", label: "Events", icon: Zap },
]

export function AppSidebar({
  user,
  onSearch,
  onShortcuts,
}: {
  user: User
  onSearch: () => void
  onShortcuts: () => void
}) {
  const { id } = useParams()
  const { pathname } = useLocation()
  const base = `/sites/${id}`
  const currentView = id ? pathname.slice(base.length).replace(/^\//, "") : null

  return (
    <Sidebar collapsible="icon">
      <SidebarHeader className="gap-2">
        <SidebarMenu>
          <SidebarMenuItem>
            <SitePicker />
          </SidebarMenuItem>
          <SidebarMenuItem>
            <SidebarMenuButton
              onClick={onSearch}
              tooltip="Search (⌘K)"
              className="text-fg-muted"
            >
              <Search />
              <span>Search</span>
              <Kbd className="ml-auto">⌘K</Kbd>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>
      <SidebarContent>
        {id && <SiteViews siteId={id} currentView={currentView} />}
        <SidebarGroup className="mt-auto">
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  isActive={pathname === "/sites"}
                  tooltip="All sites"
                >
                  <Link
                    to="/sites"
                    aria-current={pathname === "/sites" ? "page" : undefined}
                  >
                    <LayoutGrid />
                    <span>All sites</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
              {id && (
                <SidebarMenuItem>
                  <SidebarMenuButton
                    asChild
                    isActive={currentView === "settings"}
                    tooltip="Site settings"
                  >
                    <Link
                      to={`${base}/settings`}
                      aria-current={
                        currentView === "settings" ? "page" : undefined
                      }
                    >
                      <Settings />
                      <span>Site settings</span>
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              )}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>
      <SidebarFooter>
        <UserMenu user={user} onShortcuts={onShortcuts} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}

function SiteViews({
  siteId,
  currentView,
}: {
  siteId: string
  currentView: string | null
}) {
  const sc = useScope()
  const base = `/sites/${siteId}`
  return (
    <SidebarGroup>
      <SidebarGroupLabel>Analytics</SidebarGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu>
          {VIEWS.map((view) => {
            const path = view.path ? `${base}/${view.path}` : base
            return (
              <SidebarMenuItem key={view.path}>
                <SidebarMenuButton
                  asChild
                  isActive={currentView === view.path}
                  tooltip={view.label}
                >
                  <Link
                    to={`${path}${sc.search}`}
                    aria-current={
                      currentView === view.path ? "page" : undefined
                    }
                  >
                    <view.icon />
                    <span>{view.label}</span>
                  </Link>
                </SidebarMenuButton>
                {view.path === "realtime" && (
                  <LiveBadge
                    siteId={siteId}
                    onPage={currentView === "realtime"}
                  />
                )}
              </SidebarMenuItem>
            )
          })}
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  )
}

const LIVE_DOT = "size-1.5 animate-pulse rounded-full bg-positive"
const IDLE_DOT = "size-1.5 rounded-full bg-fg-muted/40"

function LiveBadge({ siteId, onPage }: { siteId: string; onPage: boolean }) {
  // On the Realtime page the badge reads the page's own query instead of polling again.
  const realtime = useRealtime(siteId, onPage)
  const visitors = realtime.data?.visitors ?? 0
  return (
    <SidebarMenuBadge className="gap-1.5 text-fg-muted">
      <span className={visitors > 0 ? LIVE_DOT : IDLE_DOT} />
      <span className="tnum">{visitors}</span>
    </SidebarMenuBadge>
  )
}

/** Filters, tabs and the picked event belong to one site's data; the period and comparison do not. */
const SITE_INDEPENDENT_PARAMS = ["period", "from", "to", "interval", "compare"]

function periodSearch(search: string): string {
  const all = new URLSearchParams(search)
  const kept = new URLSearchParams()
  for (const [name, value] of all) {
    if (SITE_INDEPENDENT_PARAMS.includes(name)) kept.append(name, value)
  }
  const text = kept.toString()
  return text ? `?${text}` : ""
}

function SitePicker() {
  const { id } = useParams()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const sc = useScope()
  const sites = useSites()
  const demo = useDemo()
  const site = sites.data?.find((option) => option.id === id)
  // Keep the current view when switching site, except settings, which belong to one site.
  const viewPath = id ? pathname.slice(`/sites/${id}`.length) : ""
  const keptPath = viewPath === "/settings" ? "" : viewPath
  const switchTo = (siteId: string) =>
    navigate(`/sites/${siteId}${keptPath}${periodSearch(sc.search)}`)

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <SidebarMenuButton
          size="lg"
          className="data-[state=open]:bg-sidebar-accent"
        >
          <span className="flex size-8 shrink-0 items-center justify-center rounded-md border border-border-strong bg-surface">
            <BrandMark className="size-4" />
          </span>
          <span className="grid min-w-0 flex-1 text-left leading-tight">
            <span className="truncate text-[13px] font-semibold text-fg">
              {site?.name ?? "mlz analytics"}
            </span>
            <span className="truncate text-xs text-fg-muted">
              {site?.domain ?? "All sites"}
            </span>
          </span>
          <ChevronsUpDown className="ml-auto text-fg-muted" />
        </SidebarMenuButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-60">
        <DropdownMenuLabel className="text-xs text-fg-muted">
          Sites
        </DropdownMenuLabel>
        {sites.data?.map((option) => (
          <DropdownMenuItem
            key={option.id}
            onSelect={() => switchTo(option.id)}
            className="flex-col items-start gap-0"
          >
            <span className="font-medium">{option.name}</span>
            <span className="text-xs text-fg-muted">{option.domain}</span>
          </DropdownMenuItem>
        ))}
        {!demo && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={() => navigate("/sites?add=1")}>
              <Plus />
              Add site
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function providerLabel(user: User) {
  if (user.provider === "github") return "GitHub"
  if (user.demo) return "Public demo"
  return "Local demo"
}

function UserMenu({
  user,
  onShortcuts,
}: {
  user: User
  onShortcuts: () => void
}) {
  const queryClient = useQueryClient()
  const { resolvedTheme, toggleTheme } = useTheme()
  const dark = resolvedTheme === "dark"

  async function logout() {
    try {
      await api.logout()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not sign out")
      return
    }
    queryClient.clear()
    window.location.assign("/")
  }

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton size="lg">
              <Avatar className="size-7 rounded-md after:rounded-md">
                {/* Initials only: the CSP allows no third-party images, and GitHub need not see the dashboard. */}
                <AvatarFallback className="rounded-md text-[10px]">
                  {user.login.slice(0, 2).toUpperCase()}
                </AvatarFallback>
              </Avatar>
              <span className="grid min-w-0 flex-1 text-left leading-tight">
                <span className="truncate text-[13px] font-medium text-fg">
                  {user.login}
                </span>
                <span className="truncate text-xs text-fg-muted">
                  {providerLabel(user)}
                </span>
              </span>
              <ChevronsUpDown className="ml-auto text-fg-muted" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent side="top" align="start" className="w-56">
            <DropdownMenuItem onSelect={toggleTheme}>
              {dark ? <Sun /> : <Moon />}
              {dark ? "Light mode" : "Dark mode"}
              <Kbd className="ml-auto">D</Kbd>
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={onShortcuts}>
              <CircleHelp />
              Keyboard shortcuts
              <Kbd className="ml-auto">?</Kbd>
            </DropdownMenuItem>
            {!user.demo && (
              <>
                <DropdownMenuSeparator />
                <DropdownMenuItem onSelect={() => void logout()}>
                  <LogOut />
                  Sign out
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}
