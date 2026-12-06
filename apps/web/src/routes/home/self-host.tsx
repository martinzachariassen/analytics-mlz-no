import { Container, DatabaseBackup, Hourglass } from "lucide-react"
import { Fragment } from "react"

import { type Card, Cards, Code, hangingIndent, Section } from "./shared"

type CommentedCode = { comment: string; code: string }

// A command that wraps continues this far in, the way a shell continuation line is indented.
const CONTINUATION_INDENT = 4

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

export function SelfHost() {
  return (
    <Section
      tint
      id="self-host"
      eyebrow="Setup"
      title="Running on your server in three commands"
      lede="Then paste one script tag into your site, and page views, sources and events show up within seconds. Single-page apps are tracked without extra code."
    >
      <div className="flex flex-col gap-10">
        <div className="flex flex-col gap-3">
          <CommentedCodeBlock entries={SETUP_COMMANDS} />
          <CommentedCodeBlock entries={SCRIPT_TAG} />
        </div>
        <Cards items={HOSTING} />
      </div>
    </Section>
  )
}

function CommentedCodeBlock({ entries }: { entries: CommentedCode[] }) {
  return (
    <div data-reveal>
      <Code>
        {entries.map((entry) => (
          <Fragment key={entry.comment}>
            <span
              className="block text-fg-muted"
              style={hangingIndent(CONTINUATION_INDENT)}
            >
              {entry.comment}
            </span>
            {entry.code.split("\n").map((line) => (
              <span
                key={line}
                className="block"
                style={hangingIndent(CONTINUATION_INDENT)}
              >
                {line}
              </span>
            ))}
          </Fragment>
        ))}
      </Code>
    </div>
  )
}
