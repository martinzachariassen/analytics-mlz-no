import { RowTable, SectionHeading } from "./shared"

const LIMITS = [
  [
    "Returning visitors across days",
    "The visitor id resets every day, by design.",
  ],
  ["Funnels, session replay, click heatmaps", "Not built."],
  [
    "Sign-in without GitHub, or separate teams",
    "GitHub sign-in with one allowlist, and every user sees every site.",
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
    <div className="flex flex-col gap-10">
      <SectionHeading eyebrow="Limits" title="When it is not the right tool" />
      <RowTable
        headings={["You need", "Why mlz analytics won't do it"]}
        rows={LIMITS}
      />
    </div>
  )
}
