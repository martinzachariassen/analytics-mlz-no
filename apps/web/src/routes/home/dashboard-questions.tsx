import {
  FileSpreadsheet,
  MousePointerClick,
  Radio,
  Tag,
  Target,
  TrendingUp,
} from "lucide-react"

import { DEMO_BLOG, DEMO_SHOP, demoLink } from "./links"
import { type Card, Cards, Section } from "./shared"

/** A question, and the demo page that answers it, if one does. */
type Question = Card & { demoPath?: string }

const QUESTIONS: Question[] = [
  {
    icon: Radio,
    title: "Who is here right now?",
    text: "Realtime: visitors in the last five minutes, the pages they are on and where they came from.",
    demoPath: `${DEMO_SHOP}/realtime`,
  },
  {
    icon: TrendingUp,
    title: "Is this better than last month?",
    text: "Every number compares with the previous period, or with the same dates last year.",
    demoPath: DEMO_BLOG,
  },
  {
    icon: Target,
    title: "Did the launch convert?",
    text: "Goals on an event or a page (/blog/* matches every post), with conversion rate and its change.",
    demoPath: DEMO_SHOP,
  },
  {
    icon: MousePointerClick,
    title: "Where does this page's traffic come from?",
    text: "Click any value to filter the whole dashboard by it, or open its detail sheet.",
    demoPath: `${DEMO_BLOG}/sources`,
  },
  {
    icon: Tag,
    title: "Which plan do people pick?",
    text: "Custom events with properties, from one HTML attribute or mlz.track().",
    demoPath: `${DEMO_SHOP}/events`,
  },
  {
    icon: FileSpreadsheet,
    title: "Can I take it to a spreadsheet?",
    text: "Every report exports CSV with the current period, filters and comparison.",
  },
]

export function DashboardQuestions({ demoURL }: { demoURL?: string }) {
  const cards = QUESTIONS.map((question) => toCard(question, demoURL))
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
      <Cards items={cards} columns="sm:grid-cols-2 xl:grid-cols-3" />
    </Section>
  )
}

function toCard(question: Question, demoURL?: string): Card {
  const { demoPath, ...card } = question
  if (!demoURL || demoPath === undefined) return card
  return {
    ...card,
    link: {
      href: demoLink(demoURL, demoPath),
      label: "See it in the demo",
      event: { name: "demo-open", position: "questions" },
    },
  }
}
