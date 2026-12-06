import { Container, DatabaseBackup, Hourglass } from "lucide-react"
import { Fragment } from "react"

import { type Card, Cards, Code, Section } from "./shared"

type CommentedCode = { comment: string; code: string }

const COMPOSE = "docker compose -f deploy/docker/docker-compose.yml"

const SETUP_COMMANDS: CommentedCode[] = [
  {
    comment: "# 1. configure: PUBLIC_URL, a GitHub OAuth app, allowed users",
    code: "cp deploy/docker/.env.example deploy/docker/.env",
  },
  {
    comment: "# 2. start the server and dashboard",
    code: `${COMPOSE} up -d --build`,
  },
  {
    comment: "# 3. add a site, then copy its id into the script tag",
    code: `${COMPOSE} exec analytics analytics sites add -domain example.com`,
  },
]

const SCRIPT_TAG: CommentedCode[] = [
  {
    comment: "<!-- in <head> -->",
    code: [
      '<script defer src="https://t.example.com/api/script.js"',
      '        data-site="SITE_ID"></script>',
    ].join("\n"),
  },
]

const GOAL_BUTTON: CommentedCode[] = [
  {
    comment: "<!-- a goal -->",
    code: '<button data-mlz-event="signup">Sign up</button>',
  },
]

const HOSTING: Card[] = [
  {
    icon: Container,
    title: "Anywhere Docker runs",
    text: "A VPS, a home server or Cloud Run. Terraform for Google Cloud is included.",
  },
  {
    icon: DatabaseBackup,
    title: "Backed up continuously",
    text: "Litestream copies the SQLite file to object storage and restores it when the database is missing.",
  },
  {
    icon: Hourglass,
    title: "Your retention",
    text: "Keep events forever or set RETENTION_DAYS. Purge a site's events from the command line.",
  },
]

const STEPS = [
  {
    title: "Add your site",
    text: "Give it a name and a domain in the dashboard.",
  },
  {
    title: "Paste one line",
    text: "Put the script tag in your site's <head>. No configuration needed.",
  },
  {
    title: "Watch the numbers",
    text: "Visitors, pages, sources and events show up within seconds. Single-page apps are tracked without extra code.",
  },
]

export function SelfHost() {
  return (
    <Section
      id="self-host"
      eyebrow="Setup"
      title="Running on your server in three commands"
    >
      <div className="flex flex-col gap-10">
        <CommentedCodeBlock entries={SETUP_COMMANDS} />
        <Cards items={HOSTING} />
        <div className="grid gap-10 md:grid-cols-2">
          <Steps />
          <div className="flex flex-col justify-center gap-3">
            <CommentedCodeBlock entries={SCRIPT_TAG} />
            <CommentedCodeBlock entries={GOAL_BUTTON} />
          </div>
        </div>
      </div>
    </Section>
  )
}

function CommentedCodeBlock({ entries }: { entries: CommentedCode[] }) {
  const lastIndex = entries.length - 1
  return (
    <div data-reveal>
      <Code>
        {entries.map((entry, index) => (
          <Fragment key={entry.comment}>
            <span className="text-fg-muted">{entry.comment}</span>
            {"\n"}
            {entry.code}
            {index < lastIndex && "\n"}
          </Fragment>
        ))}
      </Code>
    </div>
  )
}

function Steps() {
  return (
    <ol data-reveal="group" className="flex flex-col">
      {STEPS.map((step, index) => (
        <li
          key={step.title}
          className="flex gap-5 border-b py-5 first:pt-0 last:border-0"
        >
          <span className="display text-[36px] text-accent-deep">
            {index + 1}
          </span>
          <div className="flex flex-col gap-1">
            <h3 className="text-copy font-medium">{step.title}</h3>
            <p className="text-copy text-fg-secondary">{step.text}</p>
          </div>
        </li>
      ))}
    </ol>
  )
}
