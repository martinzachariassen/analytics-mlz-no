import {
  FileSpreadsheet,
  MousePointerClick,
  Radio,
  Tag,
  Target,
  TrendingUp,
} from "lucide-react"

import { type Card, Cards, Section } from "./shared"

const QUESTIONS: Card[] = [
  {
    icon: Radio,
    title: "Who is here right now?",
    text: "Realtime: visitors in the last five minutes, the pages they are on and where they came from.",
  },
  {
    icon: TrendingUp,
    title: "Is this better than last month?",
    text: "Every number compares with the previous period, or with the same dates last year.",
  },
  {
    icon: Target,
    title: "Did the launch convert?",
    text: "Goals on an event or a page (/blog/* matches every post), with conversion rate and its change.",
  },
  {
    icon: MousePointerClick,
    title: "Where does this page's traffic come from?",
    text: "Click any value to filter the whole dashboard by it, or open its detail sheet.",
  },
  {
    icon: Tag,
    title: "Which plan do people pick?",
    text: "Custom events with properties, from one HTML attribute or mlz.track().",
  },
  {
    icon: FileSpreadsheet,
    title: "Can I take it to a spreadsheet?",
    text: "Every report exports CSV with the current period, filters and comparison.",
  },
]

export function DashboardQuestions() {
  return (
    <Section
      tint
      eyebrow="The dashboard"
      title={
        <>
          Questions it <em>answers</em>
        </>
      }
      lede="Period, comparison and filters live in the URL, so any view can be bookmarked or shared with anyone else who can sign in. ⌘K and keyboard shortcuts cover the common actions."
    >
      <Cards items={QUESTIONS} columns="sm:grid-cols-2 xl:grid-cols-3" />
    </Section>
  )
}
