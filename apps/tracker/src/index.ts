// Entry point for script.js:
//   <script defer src="https://analytics.example.com/api/script.js" data-site="SITE_ID"></script>
//
// Optional attributes:
//   data-api="https://…/api/event"  collection endpoint (default: same origin as the script)
//   data-auto="false"               disable automatic page views
//   data-hash="true"                include #hash in paths (hash routers)
//   data-allow-localhost="true"     track on localhost
//   data-respect-dnt="true"         honour Do Not Track
import { type Api, init } from "./core";

declare global {
  interface Window {
    mlz?: Api;
  }
}

const script = document.currentScript as HTMLScriptElement | null;
const dataset = script?.dataset;

// An inline script without data-api has no origin to post to, and must not throw into the page.
if (dataset?.site && (dataset.api || script!.src) && !window.mlz) {
  window.mlz = init({
    site: dataset.site,
    endpoint: dataset.api || new URL("/api/event", script!.src).href,
    auto: dataset.auto !== "false",
    hash: dataset.hash === "true",
    allowLocalhost: dataset.allowLocalhost === "true",
    respectDnt: dataset.respectDnt === "true",
  });
}
