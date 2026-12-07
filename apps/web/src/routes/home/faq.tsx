import { Plus } from "lucide-react"
import type { ReactNode, SyntheticEvent } from "react"

import { trackEvent } from "@/lib/tracking"

import { InlineCode, SectionHeading } from "./shared"

/** `id` names the question in the faq-open event, so its numbers survive a rewording. */
const FAQ: { id: string; question: string; answer: ReactNode }[] = [
  {
    id: "cookie-banner",
    question: "Do I need a cookie banner?",
    answer:
      "mlz analytics sets no cookies and stores no personal data, which in most jurisdictions means no consent banner is needed for this kind of measurement. That is not legal advice; check the rules that apply to you.",
  },
  {
    id: "server-logs",
    question: "Why not just read my server logs?",
    answer:
      "Logs count bots, assets and prefetches, and keep full IP addresses. mlz analytics drops known bots, counts page changes in single-page apps, records goals and custom events, and never writes an IP address to disk.",
  },
  {
    id: "country",
    question: "Where does the country come from?",
    answer:
      "A local DB-IP Lite database. The lookup happens on your server, the IP address never leaves it, and only the two-letter country is kept.",
  },
  {
    id: "exclude-own-visits",
    question: "Can I exclude my own visits?",
    answer: (
      <>
        Yes. Run{" "}
        <InlineCode>localStorage.setItem("mlz_ignore", "true")</InlineCode> in
        the browser console on your site, and the script sends nothing from that
        browser.
      </>
    ),
  },
  {
    id: "export-delete",
    question: "Can I get my data out, or delete it?",
    answer: (
      <>
        Every report has a CSV export.{" "}
        <InlineCode>analytics events purge</InlineCode> deletes events, and{" "}
        <InlineCode>RETENTION_DAYS</InlineCode> deletes old ones automatically.
      </>
    ),
  },
]

export function Faq() {
  return (
    <div id="faq" className="flex scroll-mt-24 flex-col gap-10">
      <SectionHeading eyebrow="FAQ" title="Questions people ask first" />
      <div data-reveal="group" className="flex flex-col border-t">
        {FAQ.map(({ id, question, answer }) => (
          <details
            key={id}
            onToggle={(event) => trackOpen(event, id)}
            className="group border-b"
          >
            <summary className="flex cursor-pointer list-none items-center justify-between gap-4 py-4 text-copy font-medium transition-colors duration-(--motion-fast) hover:text-accent-deep [&::-webkit-details-marker]:hidden">
              {question}
              <Plus
                aria-hidden
                className="size-4 shrink-0 text-fg-muted transition-transform duration-(--motion-base) group-open:rotate-45"
              />
            </summary>
            <p className="max-w-[70ch] pb-5 text-copy text-fg-secondary">
              {answer}
            </p>
          </details>
        ))}
      </div>
    </div>
  )
}

function trackOpen(event: SyntheticEvent<HTMLDetailsElement>, id: string) {
  if (!event.currentTarget.open) return
  trackEvent("faq-open", { question: id })
}
