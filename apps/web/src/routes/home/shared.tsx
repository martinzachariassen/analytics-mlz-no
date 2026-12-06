import { ArrowRight, type LucideIcon } from "lucide-react"
import type { CSSProperties, ReactNode } from "react"

export type Card = {
  icon: LucideIcon
  title: string
  text: string
  /** A link under the text, counted with data-mlz-event when `event` is set. */
  link?: CardLink
}

export type CardLink = {
  href: string
  label: string
  event?: { name: string; position: string }
}

/** The `.rise` entrance animation staggers elements by their `--i`. */
export function riseOrder(index: number): CSSProperties {
  return { "--i": index } as CSSProperties
}

/**
 * A page section. "split" puts the heading beside the content, for sections that are read;
 * "stacked" puts it above, so wide content such as a card grid gets the whole width.
 */
export function Section({
  id,
  tint,
  layout = "split",
  eyebrow,
  title,
  lede,
  children,
}: {
  id?: string
  tint?: boolean
  layout?: "split" | "stacked"
  eyebrow: string
  title: ReactNode
  lede?: ReactNode
  children: ReactNode
}) {
  const grid =
    layout === "split" ? "lg:grid-cols-[1fr_2fr] lg:gap-16" : "lg:gap-14"
  return (
    <section
      id={id}
      className={`scroll-mt-16 border-t ${tint ? "bg-surface" : ""}`}
    >
      <div
        className={`mx-auto grid max-w-[1200px] gap-10 px-4 py-20 sm:px-8 lg:py-24 ${grid}`}
      >
        <SectionHeading
          eyebrow={eyebrow}
          title={title}
          lede={lede}
          wide={layout === "stacked"}
        />
        {children}
      </div>
    </section>
  )
}

/** Eyebrow, headline and lede. Wide puts the lede beside the headline on large screens. */
export function SectionHeading({
  eyebrow,
  title,
  lede,
  wide,
}: {
  eyebrow: string
  title: ReactNode
  lede?: ReactNode
  wide?: boolean
}) {
  const wideLayout = wide ? "lg:grid lg:grid-cols-2 lg:items-end lg:gap-16" : ""
  return (
    <div data-reveal="group" className={`flex flex-col gap-4 ${wideLayout}`}>
      <div className="flex flex-col gap-4">
        <p className="eyebrow flex items-center gap-2 text-accent-deep">
          <span className="h-px w-6 bg-violet" />
          {eyebrow}
        </p>
        <h2 className="display max-w-[18ch] text-[clamp(2rem,1.6rem+1.6vw,2.75rem)] text-balance">
          {title}
        </h2>
      </div>
      {lede && (
        <p className="max-w-[46ch] text-lede text-fg-secondary">{lede}</p>
      )}
    </div>
  )
}

export function Cards({
  items,
  columns = "sm:grid-cols-3",
}: {
  items: Card[]
  columns?: string
}) {
  return (
    // One reveal for the grid: its 1 px gaps are its background, which must not show alone.
    <ul
      data-reveal
      className={`grid gap-px self-start overflow-hidden rounded-brand border bg-border ${columns}`}
    >
      {items.map(({ icon, title, text, link }) => (
        <li
          key={title}
          className={`flex flex-col gap-2 bg-surface p-6 ${link ? "card-link relative" : ""}`}
        >
          <IconTile icon={icon} />
          <h3 className="mt-2 text-copy font-medium">{title}</h3>
          <p className="text-copy text-fg-secondary">{text}</p>
          {link && <CardLinkAnchor link={link} title={title} />}
        </li>
      ))}
    </ul>
  )
}

function CardLinkAnchor({ link, title }: { link: CardLink; title: string }) {
  return (
    <a
      href={link.href}
      data-mlz-event={link.event?.name}
      data-mlz-event-position={link.event?.position}
      // The ::after covers the card, so the whole card is the link's target.
      className="mt-auto flex items-center gap-1 pt-2 text-sm font-medium text-accent-deep after:absolute after:inset-0"
    >
      {link.label}
      {/* Every card has the same label; the title tells the links apart for screen readers. */}
      <span className="sr-only">: {title}</span>
      <ArrowRight aria-hidden className="card-arrow size-3.5" />
    </a>
  )
}

/** A table whose first column names each row and whose second column explains it. */
export function RowTable({
  headings,
  rows,
}: {
  headings: readonly [string, string]
  rows: readonly (readonly [string, string])[]
}) {
  const [nameHeading, explanationHeading] = headings
  return (
    <div data-reveal className="overflow-hidden rounded-brand border">
      <table className="w-full text-left text-copy">
        <thead className="bg-surface-2 text-xs text-fg-muted">
          <tr>
            <th scope="col" className="px-4 py-3 font-medium">
              {nameHeading}
            </th>
            <th scope="col" className="px-4 py-3 font-medium">
              {explanationHeading}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map(([name, explanation]) => (
            <tr key={name} className="border-t align-top">
              <th scope="row" className="px-4 py-3 font-medium">
                {name}
              </th>
              <td className="px-4 py-3 text-fg-secondary">{explanation}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function Code({
  children,
  highlight,
}: {
  children: ReactNode
  highlight?: boolean
}) {
  return (
    // Wraps instead of scrolling sideways: a scroll box would need keyboard focus (WCAG).
    <pre
      className={`rounded-brand border p-5 font-mono text-[13px] leading-relaxed whitespace-pre-wrap wrap-anywhere text-fg ${highlight ? "border-transparent bg-tint" : "bg-surface-2"}`}
    >
      <code>{children}</code>
    </pre>
  )
}

/**
 * For one line of a Code block: when it wraps, the rest starts `characters` in, under the value,
 * instead of back at the left edge.
 */
export function hangingIndent(characters: number): CSSProperties {
  return { paddingLeft: `${characters}ch`, textIndent: `-${characters}ch` }
}

export function InlineCode({ children }: { children: ReactNode }) {
  return (
    <code className="rounded-sm bg-surface-2 px-1 py-0.5 font-mono text-[0.9em] wrap-anywhere">
      {children}
    </code>
  )
}

export function IconTile({ icon: Icon }: { icon: LucideIcon }) {
  return (
    <span className="grid size-9 place-items-center rounded-brand bg-tint text-accent-deep">
      <Icon aria-hidden className="size-4" />
    </span>
  )
}
