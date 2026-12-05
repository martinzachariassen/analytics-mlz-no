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

export function Section({
  id,
  tint,
  eyebrow,
  title,
  lede,
  children,
}: {
  id?: string
  tint?: boolean
  eyebrow: string
  title: ReactNode
  lede?: ReactNode
  children: ReactNode
}) {
  return (
    <section
      id={id}
      className={`scroll-mt-6 border-t ${tint ? "bg-surface" : ""}`}
    >
      <div className="mx-auto grid max-w-[1200px] gap-10 px-4 py-20 sm:px-8 lg:grid-cols-[1fr_2fr]">
        <div className="flex flex-col gap-4">
          <p className="eyebrow flex items-center gap-2 text-accent-deep">
            <span className="h-px w-6 bg-violet" />
            {eyebrow}
          </p>
          <h2 className="display max-w-[14ch] text-[40px] text-balance sm:text-[48px]">
            {title}
          </h2>
          {lede && (
            <p className="max-w-[46ch] leading-relaxed text-fg-secondary">
              {lede}
            </p>
          )}
        </div>
        {children}
      </div>
    </section>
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
    <ul
      className={`grid gap-px self-start overflow-hidden rounded-brand border bg-border ${columns}`}
    >
      {items.map(({ icon, title, text, link }) => (
        <li key={title} className="flex flex-col gap-2 bg-surface p-5">
          <IconTile icon={icon} />
          <h3 className="font-medium">{title}</h3>
          <p className="text-sm leading-relaxed text-fg-secondary">{text}</p>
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
      className="group mt-auto flex items-center gap-1 pt-1 text-sm font-medium text-accent-deep hover:underline hover:underline-offset-4"
    >
      {link.label}
      {/* Every card has the same label; the title tells the links apart for screen readers. */}
      <span className="sr-only">: {title}</span>
      <ArrowRight
        aria-hidden
        className="size-3.5 transition-transform group-hover:translate-x-0.5"
      />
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
    <div className="overflow-hidden rounded-brand border">
      <table className="w-full text-left text-sm">
        <thead className="bg-surface-2 text-xs text-fg-muted">
          <tr>
            <th scope="col" className="px-4 py-2.5 font-medium">
              {nameHeading}
            </th>
            <th scope="col" className="px-4 py-2.5 font-medium">
              {explanationHeading}
            </th>
          </tr>
        </thead>
        <tbody>
          {rows.map(([name, explanation]) => (
            <tr key={name} className="border-t align-top">
              <th scope="row" className="px-4 py-2.5 font-medium">
                {name}
              </th>
              <td className="px-4 py-2.5 text-fg-secondary">{explanation}</td>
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
      className={`rounded-brand border p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap wrap-anywhere text-fg ${highlight ? "border-transparent bg-tint" : "bg-surface-2"}`}
    >
      <code>{children}</code>
    </pre>
  )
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
    <span className="grid size-8 place-items-center rounded-brand bg-tint text-accent-deep">
      <Icon aria-hidden className="size-4" />
    </span>
  )
}
