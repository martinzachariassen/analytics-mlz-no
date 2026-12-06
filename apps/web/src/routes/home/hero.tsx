import { ProductShowcase } from "./product-showcase"
import { riseOrder } from "./shared"
import { SignIn, type SignInOptions } from "./sign-in"

// Each figure must stay true without anyone remembering to update it: the script size is
// the CI budget (apps/tracker/check-size.mjs), not a measurement.
const FACTS = [
  ["< 1.1 KB", "tracking script, gzipped"],
  ["0", "cookies"],
  ["1", "Go binary and a SQLite file"],
  ["MIT", "open source licence"],
] as const

export function Hero({ signIn }: { signIn: SignInOptions }) {
  return (
    <section className="mx-auto flex max-w-[1200px] flex-col gap-12 px-4 pt-10 pb-20 sm:px-8 lg:gap-16 lg:pt-20 lg:pb-28">
      <div className="grid gap-8 lg:grid-cols-[1.2fr_1fr] lg:items-end lg:gap-16">
        <div className="flex flex-col gap-6">
          <p className="rise flex items-center gap-2 self-start rounded-brand bg-tint px-3 py-2 text-xs font-medium text-fg-secondary">
            <span className="size-1.5 rounded-full bg-violet" />
            Cookie-free <span className="text-accent-deep">/</span> self-hosted{" "}
            <span className="text-accent-deep">/</span> open source
          </p>
          <h1 className="display rise-slide text-[clamp(2.75rem,1.6rem+4.6vw,4.75rem)] text-balance">
            Honest numbers, <em>nothing</em> more.
          </h1>
        </div>
        <div className="flex flex-col gap-6 lg:pb-2">
          <p
            className="rise max-w-[46ch] text-lede text-fg-secondary"
            style={riseOrder(1)}
          >
            Visitors, pages, sources and goals for your sites, counted without
            cookies and without storing IP addresses. One Go binary and a SQLite
            file on your own server, so the data stays yours.
          </p>
          <div className="rise" style={riseOrder(2)}>
            <SignIn options={signIn} />
          </div>
        </div>
      </div>
      <div className="rise" style={riseOrder(3)}>
        <ProductShowcase demoURL={signIn.demoURL} />
      </div>
      <Facts />
    </section>
  )
}

function Facts() {
  return (
    <dl
      data-reveal
      className="grid grid-cols-2 gap-px overflow-hidden rounded-brand border bg-border sm:grid-cols-4"
    >
      {FACTS.map(([value, label]) => (
        // Reversed so the figure reads first; justify-end keeps every figure on the top line.
        <div
          key={label}
          className="flex flex-col-reverse justify-end gap-1 bg-surface p-5"
        >
          <dt className="text-sm text-fg-muted">{label}</dt>
          <dd className="figure text-[28px] whitespace-nowrap">{value}</dd>
        </div>
      ))}
    </dl>
  )
}
