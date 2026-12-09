export type Props = Record<string, string | number | boolean>;

export interface Config {
  /** Site id from the dashboard. */
  site: string;
  /** Absolute URL of the collection endpoint. */
  endpoint: string;
  /** Track page views automatically (default true). */
  auto: boolean;
  /** Include the URL hash in page paths, for hash-based routers (default false). */
  hash: boolean;
  /** Also track on localhost / file: (default false). */
  allowLocalhost: boolean;
  /** Honour navigator.doNotTrack (default false; tracking is already anonymous). */
  respectDnt: boolean;
}

export interface Api {
  /** Send a custom event, e.g. track('signup', { plan: 'pro' }). */
  track(name: string, props?: Props): void;
  /** Send a page view manually (useful with data-auto="false"). */
  pageview(url?: string): void;
}

interface Payload {
  type: "pageview" | "event";
  name?: string;
  url: string;
  referrer?: string;
  props?: Props;
}

/**
 * Replaced at build time: false in script.js (esbuild --define), true in tests (vitest define).
 * Code behind `MLZ_TEST` is removed from the production bundle.
 */
declare const MLZ_TEST: boolean;

declare global {
  interface Navigator {
    /** Global Privacy Control, the browser's "do not sell or share" signal. Not in every browser. */
    globalPrivacyControl?: boolean;
  }
}

/** Starts tracking and returns the public API (plus `stop`, in tests only). */
export function init(cfg: Config): Api & { stop?(): void } {
  const disabled = isDisabled(cfg);
  // The last page view's URL without its query: utm_* tags alone do not make a new page.
  let lastPage = "";

  function send(p: Payload): void {
    if (disabled) return;
    // Nothing here may throw into the host page: a tracker must never break a router or a click.
    try {
      // A string body is sent as text/plain, a CORS-safelisted type, so no preflight is needed.
      // Only the referrer's scheme and host leave the browser. Not URL.origin: that is "null" for
      // app referrers such as android-app://com.google.android.gm/.
      const body = JSON.stringify({
        site: cfg.site,
        ...p,
        referrer: p.referrer?.split("/", 3).join("/"),
      });
      // Not sendBeacon: on a page with Referrer-Policy no-referrer or same-origin, Firefox and Safari
      // send it with `Origin: null`, which the server refuses.
      fetch(cfg.endpoint, { method: "POST", body, keepalive: true }).catch(() => {});
    } catch {}
  }

  function pageview(url = location.href): void {
    try {
      url = cleanUrl(url, cfg.hash);
    } catch {
      return;
    }
    // Compared without the query, so a replaceState that changes only query parameters (a search
    // box, a filter, or a site tidying utm_* tags out of the address bar) or the hash outside hash
    // mode is not a new page view.
    const page = url.replace(/\?[^#]*/, "");
    if (page === lastPage) return;
    // The referrer only describes how the visitor arrived, so it is sent with the first page view only.
    send({ type: "pageview", url, referrer: lastPage ? undefined : document.referrer || undefined });
    lastPage = page;
  }

  function track(name: string, props?: Props): void {
    if (name) send({ type: "event", name, url: cleanUrl(location.href, cfg.hash), props });
  }

  function onClick(e: MouseEvent): void {
    // auxclick also fires for the right button; only a middle-click opens a link.
    if (e.type === "auxclick" && e.button !== 1) return;
    const target = e.target as Element | null;

    const tracked = target?.closest?.<HTMLElement>("[data-mlz-event]");
    if (tracked) {
      track(tracked.dataset.mlzEvent!, dataProps(tracked));
      return;
    }

    const link = target?.closest?.<HTMLAnchorElement>("a[href]");
    if (link && /^https?:$/.test(link.protocol) && link.host !== location.host) {
      // Origin and path only: a link's query string or fragment can carry tokens, and is not ours to keep.
      track("outbound-link", { url: link.origin + link.pathname });
    }
  }

  // A router may navigate while the page is still prerendering; prerenderingchange counts it.
  const onNavigate = () => (document as Document & { prerendering?: boolean }).prerendering || pageview();
  // A page restored from the back-forward cache is a new view, but `load` does not fire again.
  const onPageShow = (e: PageTransitionEvent) => {
    if (e.persisted) {
      lastPage = "";
      pageview();
    }
  };
  const push = history.pushState;
  const replace = history.replaceState;

  document.addEventListener("click", onClick, true);
  document.addEventListener("auxclick", onClick, true);

  if (cfg.auto) {
    // Routers navigate with pushState and redirect with replaceState; both change the page.
    history.pushState = function (this: History, ...args: Parameters<History["pushState"]>) {
      push.apply(this, args);
      onNavigate();
    };
    history.replaceState = function (this: History, ...args: Parameters<History["replaceState"]>) {
      replace.apply(this, args);
      onNavigate();
    };
    addEventListener("popstate", onNavigate);
    addEventListener("pageshow", onPageShow);
    if (cfg.hash) addEventListener("hashchange", onNavigate);

    // Don't count prerendered pages (Speculation Rules) until the user actually navigates to
    // them. The event fires once, and only on a page that was prerendering.
    document.addEventListener("prerenderingchange", onNavigate);
    onNavigate();
  }

  return MLZ_TEST
    ? {
        track,
        pageview,
        stop() {
          document.removeEventListener("click", onClick, true);
          document.removeEventListener("auxclick", onClick, true);
          removeEventListener("popstate", onNavigate);
          removeEventListener("pageshow", onPageShow);
          removeEventListener("hashchange", onNavigate);
          document.removeEventListener("prerenderingchange", onNavigate);
          if (cfg.auto) {
            history.pushState = push;
            history.replaceState = replace;
          }
        },
      }
    : { track, pageview };
}

/**
 * The page URL as sent: query parameters other than utm_* are dropped (they can carry tokens), and
 * so is the hash unless `hash` is set. The server drops a query inside a hash route.
 */
export function cleanUrl(href: string, hash?: boolean): string {
  const u = new URL(href, location.href);
  if (!hash) u.hash = "";
  u.search = `${new URLSearchParams([...u.searchParams].filter(([k]) => /^utm_/.test(k)))}`;
  return u.href;
}

/** Collects data-mlz-event-* attributes as props: data-mlz-event-plan="pro" -> { plan: "pro" }. */
export function dataProps(el: HTMLElement): Props | undefined {
  let props: Props | undefined;
  for (const key in el.dataset) {
    if (/^mlzEvent./.test(key)) {
      props ??= {};
      props[key[8]!.toLowerCase() + key.slice(9)] = el.dataset[key]!;
    }
  }
  return props;
}

/** Hostnames that mean "this is a developer's machine": loopback, *.localhost, or no host (file:). */
const localHost = /^(localhost|.+\.localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|\[::1\]|)$/;

function isDisabled(cfg: Config): boolean | undefined {
  try {
    return (
      (!cfg.allowLocalhost && localHost.test(location.hostname)) ||
      navigator.webdriver ||
      // Global Privacy Control is honoured always: the visitor asked, and a site cannot opt out.
      navigator.globalPrivacyControl ||
      (cfg.respectDnt && navigator.doNotTrack === "1") ||
      // Lets site owners exclude their own visits: localStorage.setItem("mlz_ignore", "true")
      localStorage.mlz_ignore === "true"
    );
  } catch {
    // Only the localStorage opt-out check can throw (privacy mode, sandboxed iframe), so track.
    return false;
  }
}
