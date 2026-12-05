import { DashboardPreview } from "./dashboard-preview"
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
    <section className="mx-auto grid max-w-[1200px] items-center gap-14 px-4 pt-14 pb-20 sm:px-8 lg:grid-cols-[1.1fr_1fr] lg:pt-24 lg:pb-28">
      <div className="flex flex-col gap-7">
        <p className="rise flex items-center gap-2 self-start rounded-brand bg-tint px-3 py-2 text-xs font-medium text-fg-secondary">
          <span className="size-1.5 rounded-full bg-violet" />
          Cookie-free <span className="text-accent-deep">/</span> self-hosted{" "}
          <span className="text-accent-deep">/</span> open source
        </p>
        <h1
          className="display rise text-[44px] text-balance sm:text-[64px] lg:text-[76px]"
          style={riseOrder(1)}
        >
          Honest numbers, <em>nothing</em> more.
        </h1>
        <p
          className="rise max-w-[46ch] text-[17px] leading-relaxed text-fg-secondary"
          style={riseOrder(2)}
        >
          Visitors, pages, sources and goals for your sites, counted without
          cookies and without storing IP addresses. One Go binary and a SQLite
          file on your own server, so the data stays yours.
        </p>
        <div className="rise" style={riseOrder(3)}>
          <SignIn options={signIn} />
        </div>
        <Facts />
      </div>
      <div className="rise" style={riseOrder(5)}>
        <DashboardPreview demoURL={signIn.demoURL} />
      </div>
    </section>
  )
}

function Facts() {
  return (
    <dl
      className="rise grid grid-cols-2 gap-px overflow-hidden rounded-brand border bg-border sm:grid-cols-4"
      style={riseOrder(4)}
    >
      {FACTS.map(([value, label]) => (
        <div key={label} className="flex flex-col-reverse gap-1 bg-surface p-4">
          <dt className="text-xs text-fg-muted">{label}</dt>
          <dd className="figure text-[22px] whitespace-nowrap">{value}</dd>
        </div>
      ))}
    </dl>
  )
}
