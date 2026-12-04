import { RowTable, Section } from "./shared"

const LIMITS = [
  [
    "Returning visitors across days",
    "The visitor id resets every day, by design.",
  ],
  [
    "Funnels, session replay, click heatmaps",
    "Not built. Funnels are on the roadmap, not yet scheduled.",
  ],
  [
    "Sign-in without GitHub, or separate teams",
    "GitHub sign-in with one allowlist, and every user sees every site. Another identity provider is planned.",
  ],
  [
    "Several server instances",
    "One instance and one SQLite file: simple to run, not built to scale out.",
  ],
  [
    "A configuration that never changes",
    "Before 1.0, configuration and schema can still change between minor versions.",
  ],
] as const

export function Limits() {
  return (
    <Section
      eyebrow="Limits"
      title={
        <>
          When it is <em>not</em> the right tool
        </>
      }
    >
      <RowTable headings={["You need", "Why mlz won't do it"]} rows={LIMITS} />
    </Section>
  )
}
