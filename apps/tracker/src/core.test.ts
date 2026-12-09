import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { type Config, cleanUrl, dataProps, init } from "./core";

// Provided by the happy-dom test environment.
declare global {
  interface Window {
    happyDOM: { setURL(url: string): void };
  }
}

const base: Config = {
  site: "site123",
  endpoint: "https://stats.example.com/api/event",
  auto: true,
  hash: false,
  allowLocalhost: false,
  respectDnt: false,
};

let sent: Array<Record<string, unknown>>;
const stops: Array<() => void> = [];

/** Starts the tracker and registers it for cleanup after the test. */
function start(cfg: Config) {
  const t = init(cfg);
  stops.push(t.stop!);
  return t;
}

/** Replaces fetch with one that records what was sent. */
function mockFetch() {
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, options: { body: string }) => {
      sent.push(JSON.parse(options.body));
      return Promise.resolve(new Response());
    })
  );
}

beforeEach(() => {
  sent = [];
  window.happyDOM.setURL("https://www.example.com/start?utm_source=newsletter#top");
  document.body.innerHTML = "";
  localStorage.clear();
  // happy-dom reports itself as an automated browser; the tracker would ignore it.
  Object.defineProperty(navigator, "webdriver", { configurable: true, value: false });
  mockFetch();
});

afterEach(() => {
  while (stops.length) stops.pop()!();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  Object.defineProperty(navigator, "doNotTrack", { configurable: true, value: null });
  Object.defineProperty(navigator, "globalPrivacyControl", { configurable: true, value: undefined });
});

describe("cleanUrl", () => {
  it("keeps origin, path, hash and UTM tags only", () => {
    expect(cleanUrl("https://a.example/p?x=1&utm_source=nl&y=2#/route", true)).toBe(
      "https://a.example/p?utm_source=nl#/route"
    );
    expect(cleanUrl("https://a.example/p?session=abc")).toBe("https://a.example/p");
    expect(cleanUrl("https://a.example/")).toBe("https://a.example/");
    expect(cleanUrl("https://a.example/p#top")).toBe("https://a.example/p");
  });
});

describe("page views", () => {
  it("sends an initial page view without the hash", () => {
    start(base);
    expect(sent).toEqual([
      { site: "site123", type: "pageview", url: "https://www.example.com/start?utm_source=newsletter" },
    ]);
  });

  it("sends the referrer's origin with the first page view only", () => {
    vi.spyOn(document, "referrer", "get").mockReturnValue("https://news.example.org/item?id=1&auth=secret");
    start(base);
    history.pushState({}, "", "/a");
    expect(sent.map((p) => p.referrer)).toEqual(["https://news.example.org", undefined]);
  });

  it("keeps the host of an app referrer, whose URL origin is opaque", () => {
    vi.spyOn(document, "referrer", "get").mockReturnValue("android-app://com.google.android.gm/path");
    start(base);
    expect(sent[0]!.referrer).toBe("android-app://com.google.android.gm");
  });

  it("sends no query parameters except UTM tags", () => {
    window.happyDOM.setURL("https://www.example.com/reset?token=secret&utm_campaign=launch&email=a%40b.no");
    start(base);
    expect(sent[0]!.url).toBe("https://www.example.com/reset?utm_campaign=launch");
  });

  it("tracks SPA navigation via pushState and popstate, ignoring duplicates", () => {
    start(base);
    history.pushState({}, "", "/a");
    history.pushState({}, "", "/a"); // duplicate
    history.pushState({}, "", "/b");
    window.dispatchEvent(new PopStateEvent("popstate"));
    expect(sent.map((p) => p.url)).toEqual([
      "https://www.example.com/start?utm_source=newsletter",
      "https://www.example.com/a",
      "https://www.example.com/b",
    ]);
  });

  it("does nothing automatically when auto is false", () => {
    const api = start({ ...base, auto: false });
    expect(sent).toHaveLength(0);
    api.pageview();
    expect(sent).toHaveLength(1);
  });

  it("waits for a prerendered page to be activated", () => {
    Object.defineProperty(document, "prerendering", { configurable: true, value: true });
    start(base);
    expect(sent).toHaveLength(0);
    Object.defineProperty(document, "prerendering", { configurable: true, value: false });
    document.dispatchEvent(new Event("prerenderingchange"));
    document.dispatchEvent(new Event("prerenderingchange")); // a repeat is a duplicate
    expect(sent.map((p) => p.type)).toEqual(["pageview"]);
    delete (document as { prerendering?: boolean }).prerendering;
  });

  it("keeps the hash in hash mode and follows hashchange", () => {
    start({ ...base, hash: true });
    expect(sent[0]!.url).toBe("https://www.example.com/start?utm_source=newsletter#top");
    window.happyDOM.setURL("https://www.example.com/start?utm_source=newsletter#/docs");
    window.dispatchEvent(new Event("hashchange"));
    expect(sent[1]!.url).toBe("https://www.example.com/start?utm_source=newsletter#/docs");
  });

  it("ignores hashchange outside hash mode", () => {
    start(base);
    window.happyDOM.setURL("https://www.example.com/start?utm_source=newsletter#other");
    window.dispatchEvent(new Event("hashchange"));
    expect(sent).toHaveLength(1);
  });

  it("tracks replaceState navigations (router redirects)", () => {
    start(base);
    history.replaceState({}, "", "/login");
    history.replaceState({}, "", "/login"); // duplicate
    expect(sent.map((p) => p.url)).toEqual([
      "https://www.example.com/start?utm_source=newsletter",
      "https://www.example.com/login",
    ]);
  });

  it("ignores replaceState changes to query parameters, utm_* included", () => {
    window.happyDOM.setURL("https://www.example.com/search");
    start(base);
    history.replaceState({}, "", "/search?q=a");
    history.replaceState({}, "", "/search?q=ab&page=2");
    history.replaceState({}, "", "/search?q=ab&utm_source=nl");
    expect(sent.map((p) => p.url)).toEqual(["https://www.example.com/search"]);
  });

  it("does not count a page twice when the site removes utm_* from the address bar", () => {
    start(base);
    history.replaceState({}, "", "/start");
    expect(sent.map((p) => p.url)).toEqual(["https://www.example.com/start?utm_source=newsletter"]);
    history.pushState({}, "", "/next");
    expect(sent.map((p) => p.url)).toEqual([
      "https://www.example.com/start?utm_source=newsletter",
      "https://www.example.com/next",
    ]);
  });

  it("keeps hash routes apart in hash mode when the query changes", () => {
    window.happyDOM.setURL("https://www.example.com/app?utm_source=nl#/a");
    start({ ...base, hash: true });
    history.replaceState({}, "", "/app#/a");
    history.pushState({}, "", "/app#/b");
    expect(sent.map((p) => p.url)).toEqual([
      "https://www.example.com/app?utm_source=nl#/a",
      "https://www.example.com/app#/b",
    ]);
  });

  it("resolves a relative URL given to pageview and drops its hash outside hash mode", () => {
    const api = start({ ...base, auto: false });
    api.pageview("/docs/intro#access_token=secret");
    api.pageview("https://www.example.com/docs/intro");
    expect(sent.map((p) => p.url)).toEqual(["https://www.example.com/docs/intro"]);
  });

  it("does not count router navigations while the page is prerendering", () => {
    Object.defineProperty(document, "prerendering", { configurable: true, value: true });
    start(base);
    history.replaceState({}, "", "/redirected");
    history.pushState({}, "", "/final");
    expect(sent).toHaveLength(0);
    Object.defineProperty(document, "prerendering", { configurable: true, value: false });
    document.dispatchEvent(new Event("prerenderingchange"));
    expect(sent.map((p) => p.url)).toEqual(["https://www.example.com/final"]);
    delete (document as { prerendering?: boolean }).prerendering;
  });

  it("counts a page restored from the back-forward cache again", () => {
    const pageshow = (persisted: boolean) =>
      Object.defineProperty(new Event("pageshow"), "persisted", { value: persisted });
    start(base);
    window.dispatchEvent(pageshow(false));
    expect(sent).toHaveLength(1);
    window.dispatchEvent(pageshow(true));
    expect(sent).toHaveLength(2);
    expect(sent[1]!.url).toBe(sent[0]!.url);
  });
});

describe("sending", () => {
  it("sends with fetch and keepalive, never with sendBeacon", () => {
    const sendBeacon = vi.fn(() => true);
    Object.defineProperty(navigator, "sendBeacon", { configurable: true, value: sendBeacon });
    start(base);
    expect(fetch).toHaveBeenCalledExactlyOnceWith(base.endpoint, {
      method: "POST",
      body: JSON.stringify({
        site: "site123",
        type: "pageview",
        url: "https://www.example.com/start?utm_source=newsletter",
      }),
      keepalive: true,
    });
    expect(sendBeacon).not.toHaveBeenCalled();
  });

  it("swallows fetch errors", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new TypeError("offline")))
    );
    expect(() => start(base)).not.toThrow();
    await Promise.resolve(); // let the rejection settle; an unhandled one would fail the run
  });

  it("never throws into the page, even when sending fails synchronously", () => {
    vi.stubGlobal("fetch", () => {
      throw new TypeError("blocked by the page");
    });
    const api = start(base);
    expect(() => history.pushState({}, "", "/a")).not.toThrow();
    expect(() => api.track("x", { cyclic: 1 })).not.toThrow();
  });
});

describe("events", () => {
  it("tracks custom events via the API", () => {
    const api = start({ ...base, auto: false });
    api.track("signup", { plan: "pro", seats: 3 });
    expect(sent[0]).toMatchObject({ type: "event", name: "signup", props: { plan: "pro", seats: 3 } });
  });

  it("ignores events without a name", () => {
    const api = start({ ...base, auto: false });
    api.track("");
    expect(sent).toHaveLength(0);
  });

  it("tracks clicks on data-mlz-event elements, including nested targets", () => {
    document.body.innerHTML = `<button data-mlz-event="signup" data-mlz-event-plan="pro" data-mlz-event-billing-cycle="yearly"><span id="inner">Go</span></button>`;
    start({ ...base, auto: false });
    document.getElementById("inner")!.click();
    expect(sent[0]).toMatchObject({ name: "signup", props: { plan: "pro", billingCycle: "yearly" } });
  });

  it("ignores the old data-track attribute", () => {
    document.body.innerHTML = `<button id="b" data-track="signup" data-track-plan="pro">Go</button>`;
    start({ ...base, auto: false });
    document.getElementById("b")!.click();
    expect(sent).toHaveLength(0);
  });

  it("tracks outbound links but not internal ones", () => {
    document.body.innerHTML = `
      <a id="out" href="https://github.com/x">GitHub</a>
      <a id="in" href="/about">About</a>
      <a id="mail" href="mailto:hi@example.com">Mail</a>`;
    start({ ...base, auto: false });
    for (const id of ["out", "in", "mail"]) {
      document.getElementById(id)!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    }
    expect(sent).toEqual([expect.objectContaining({ name: "outbound-link", props: { url: "https://github.com/x" } })]);
  });

  it("sends only the origin and path of an outbound link", () => {
    document.body.innerHTML = `<a id="out" href="https://other.example/reset?token=secret#step-2">Reset</a>`;
    start({ ...base, auto: false });
    document.getElementById("out")!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    expect(sent[0]!.props).toEqual({ url: "https://other.example/reset" });
    expect(JSON.stringify(sent)).not.toContain("secret");
  });

  it("counts middle clicks but not other auxiliary clicks", () => {
    document.body.innerHTML = `<a id="out" href="https://github.com/x">GitHub</a>`;
    start({ ...base, auto: false });
    const link = document.getElementById("out")!;
    link.dispatchEvent(new MouseEvent("auxclick", { bubbles: true, button: 1 })); // middle: opens a tab
    link.dispatchEvent(new MouseEvent("auxclick", { bubbles: true, button: 2 })); // right: context menu
    expect(sent).toHaveLength(1);
  });

  it("ignores clicks whose target is not an element", () => {
    start({ ...base, auto: false });
    expect(() => document.dispatchEvent(new MouseEvent("click", { bubbles: true }))).not.toThrow();
    expect(sent).toHaveLength(0);
  });

  it("prefers data-mlz-event over outbound tracking on the same link", () => {
    document.body.innerHTML = `<a id="l" href="https://github.com/x" data-mlz-event="github">GitHub</a>`;
    start({ ...base, auto: false });
    document.getElementById("l")!.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    expect(sent.map((p) => p.name)).toEqual(["github"]);
  });
});

describe("disabling", () => {
  it("ignores localhost unless allowed", () => {
    window.happyDOM.setURL("http://localhost:5173/");
    start(base);
    expect(sent).toHaveLength(0);

    start({ ...base, allowLocalhost: true });
    expect(sent).toHaveLength(1);
  });

  it("treats *.localhost, loopback addresses and file: as local", () => {
    for (const url of [
      "http://app.localhost/",
      "http://127.0.0.2:8080/",
      "http://0.0.0.0/",
      "http://[::1]/",
      "file:///tmp/index.html",
    ]) {
      window.happyDOM.setURL(url);
      start(base);
    }
    expect(sent).toHaveLength(0);
    window.happyDOM.setURL("http://localhost.example.com/");
    start(base);
    expect(sent).toHaveLength(1);
  });

  it("tracks when localStorage is unavailable", () => {
    const storage = Object.getOwnPropertyDescriptor(window, "localStorage")!;
    Object.defineProperty(window, "localStorage", {
      configurable: true,
      get() {
        throw new DOMException("denied", "SecurityError");
      },
    });
    try {
      start(base);
      expect(sent).toHaveLength(1);
    } finally {
      Object.defineProperty(window, "localStorage", storage);
    }
  });

  it("ignores automated browsers", () => {
    Object.defineProperty(navigator, "webdriver", { configurable: true, value: true });
    start(base);
    expect(sent).toHaveLength(0);
  });

  it("respects the mlz_ignore opt-out", () => {
    localStorage.setItem("mlz_ignore", "true");
    start(base);
    expect(sent).toHaveLength(0);
  });

  it("always honours Global Privacy Control", () => {
    Object.defineProperty(navigator, "globalPrivacyControl", { configurable: true, value: true });
    start(base);
    expect(sent).toHaveLength(0);
  });

  it("tracks when Global Privacy Control is off", () => {
    Object.defineProperty(navigator, "globalPrivacyControl", { configurable: true, value: false });
    start(base);
    expect(sent).toHaveLength(1);
  });

  it("honours Do Not Track only when asked to", () => {
    Object.defineProperty(navigator, "doNotTrack", { configurable: true, value: "1" });
    start(base);
    start({ ...base, respectDnt: true });
    expect(sent).toHaveLength(1);
  });
});

describe("dataProps", () => {
  it("maps data-mlz-event-* to camelCase props and skips data-mlz-event itself", () => {
    const el = document.createElement("div");
    el.dataset.mlzEvent = "x";
    el.dataset.mlzEventPlan = "pro";
    el.dataset.other = "nope";
    expect(dataProps(el)).toEqual({ plan: "pro" });
  });

  it("returns undefined when there are no props", () => {
    const el = document.createElement("div");
    el.dataset.mlzEvent = "x";
    expect(dataProps(el)).toBeUndefined();
  });
});
