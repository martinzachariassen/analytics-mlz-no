/// <reference types="vitest/config" />
import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig, type HtmlTagDescriptor, type Plugin } from "vite"
import { configDefaults } from "vitest/config"

// Matches <title> in index.html.
const PREVIEW_TITLE = "mlz analytics: cookie-free, self-hosted web analytics"
const DESCRIPTION =
  "Cookie-free, self-hosted web analytics. One Go binary and a SQLite file: visitors, pages, sources and goals, without storing IP addresses."
// Rendered in mlz-no with the other mlz cards, at this size. Bump ?v= when it changes, so link
// previews fetch the new one.
const PREVIEW_IMAGE = {
  path: "/og-image.png?v=2",
  width: "1200",
  height: "630",
}

/**
 * The description and link preview tags. Open Graph and X take the picture only from an absolute
 * URL, which needs the host the build is for: SITE_URL, such as https://analytics.example.com.
 * Without it the path stays relative, which some apps still follow. The canonical link points
 * search engines from the other hosts that serve the same page, such as the web.app address, to
 * SITE_URL.
 */
function linkPreview(siteURL = ""): Plugin {
  const origin = siteURL.replace(/\/+$/, "")
  const meta = (attrs: Record<string, string>): HtmlTagDescriptor => ({
    tag: "meta",
    attrs,
    injectTo: "head",
  })
  const tags = [
    meta({ name: "description", content: DESCRIPTION }),
    meta({ property: "og:type", content: "website" }),
    meta({ property: "og:site_name", content: "mlz analytics" }),
    meta({ property: "og:title", content: PREVIEW_TITLE }),
    meta({ property: "og:description", content: DESCRIPTION }),
    meta({ property: "og:image", content: origin + PREVIEW_IMAGE.path }),
    meta({ property: "og:image:width", content: PREVIEW_IMAGE.width }),
    meta({ property: "og:image:height", content: PREVIEW_IMAGE.height }),
    meta({ name: "twitter:card", content: "summary_large_image" }),
  ]
  if (origin) {
    tags.push(meta({ property: "og:url", content: `${origin}/` }))
    tags.push({
      tag: "link",
      attrs: { rel: "canonical", href: `${origin}/` },
      injectTo: "head",
    })
  }
  return {
    name: "link-preview",
    transformIndexHtml: () => tags,
  }
}

/**
 * Turns the landing page on in the build, for a host that serves it as static files and cannot
 * do it at runtime like the Go server (apps/server/internal/web), such as Firebase Hosting.
 */
function landingPage(setting = ""): Plugin {
  const on = setting === "1" || setting === "true"
  return {
    name: "landing-page",
    transformIndexHtml: (html) =>
      on
        ? html.replace(
            '<meta name="landing-page" content="off" />',
            '<meta name="landing-page" content="on" />'
          )
        : html,
  }
}

/** Small chunks a signed-in visit needs right after the entry; the others are too big to fetch speculatively. */
const APP_CHUNKS = ["app-layout", "sites"]

/**
 * Lets the browser fetch the signed-in app next to the entry instead of after it runs. A build
 * with the landing page on skips it: its visitors rarely sign in.
 */
function preloadAppChunks(landingSetting = ""): Plugin {
  const landing = landingSetting === "1" || landingSetting === "true"
  return {
    name: "preload-app-chunks",
    transformIndexHtml: {
      order: "post",
      handler(_html, context): HtmlTagDescriptor[] {
        if (landing || !context.bundle) return []
        return Object.values(context.bundle)
          .filter((file) => file.type === "chunk")
          .filter((chunk) => APP_CHUNKS.includes(chunk.name))
          .map((chunk) => ({
            tag: "link",
            attrs: { rel: "modulepreload", href: `/${chunk.fileName}` },
            injectTo: "head",
          }))
      },
    },
  }
}

type HeaderRule = {
  source?: string
  headers: { key: string; value: string }[]
}

/** What Firebase Hosting sends with every page, the Content-Security-Policy included. */
function productionHeaders(): Record<string, string> {
  const path = resolve(import.meta.dirname, "firebase.json")
  const rules: HeaderRule[] = JSON.parse(readFileSync(path, "utf8")).hosting
    .headers
  const everyPage = rules.find((rule) => rule.source === "**")
  if (!everyPage) throw new Error("firebase.json has no headers for **")
  return Object.fromEntries(everyPage.headers.map((h) => [h.key, h.value]))
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    linkPreview(process.env.SITE_URL),
    landingPage(process.env.LANDING_PAGE),
    preloadAppChunks(process.env.LANDING_PAGE),
  ],
  server: {
    // The OAuth callback and PUBLIC_URL name this port; silently moving to 5174 would break sign-in.
    strictPort: true,
    // The Go server runs on :8080 (`make run`). Same-origin /api keeps the session cookie simple,
    // exactly like Firebase Hosting's rewrite in production. API_PROXY points elsewhere.
    proxy: {
      "/api": {
        target: process.env.API_PROXY ?? "http://localhost:8080",
        xfwd: true,
      },
    },
  },
  // The end-to-end tests run against the preview, so they meet the policy production has.
  preview: { headers: productionHeaders() },
  resolve: {
    alias: {
      "@": resolve(import.meta.dirname, "./src"),
    },
  },
  test: {
    // Component tests opt into a DOM with `// @vitest-environment happy-dom`; e2e/ is Playwright.
    exclude: [...configDefaults.exclude, "e2e/**"],
    environmentOptions: {
      // The landing page and the demo add the tracking script; tests have no server to load it
      // from, and a failed load would be printed as an error.
      happyDOM: { settings: { handleDisabledFileLoadingAsSuccess: true } },
    },
  },
})
