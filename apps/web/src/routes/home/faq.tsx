import type { ReactNode, SyntheticEvent } from "react"

import { trackEvent } from "@/lib/tracking"

import { InlineCode, Section } from "./shared"

/** `id` names the question in the faq-open event, so its numbers survive a rewording. */
const FAQ: { id: string; question: string; answer: ReactNode }[] = [
  {
    id: "cookie-banner",
    question: "Do I need a cookie banner?",
    answer:
      "mlz sets no cookies and stores no personal data, which in most jurisdictions means no consent banner is needed for this kind of measurement. That is not legal advice; check the rules that apply to you.",
  },
  {
    id: "server-logs",
    question: "Why not just read my server logs?",
    answer:
      "Logs count bots, assets and prefetches, and keep full IP addresses. mlz drops known bots, counts page changes in single-page apps, records goals and custom events, and never writes an IP address to disk.",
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
    <Section
      eyebrow="FAQ"
      title={
        <>
          Questions people ask <em>first</em>
        </>
      }
    >
      <div className="flex flex-col">
        {FAQ.map(({ id, question, answer }) => (
          <details
            key={id}
            onToggle={(event) => trackOpen(event, id)}
            className="group border-b py-4 first:pt-0"
          >
            <summary className="cursor-pointer font-medium marker:text-fg-muted">
              {question}
            </summary>
            <p className="mt-2 max-w-[70ch] text-sm leading-relaxed text-fg-secondary">
              {answer}
            </p>
          </details>
        ))}
      </div>
    </Section>
  )
}

function trackOpen(event: SyntheticEvent<HTMLDetailsElement>, id: string) {
  if (!event.currentTarget.open) return
  trackEvent("faq-open", { question: id })
}
