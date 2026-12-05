import { ArrowRight } from "lucide-react"

import { GitHubIcon } from "@/components/github-icon"
import { Button } from "@/components/ui/button"

import { DOCS, REPO } from "./links"

export function ClosingCall({ demoURL }: { demoURL?: string }) {
  return (
    <section className="border-t">
      <div className="mx-4 my-16 flex max-w-[1200px] flex-col items-start gap-6 rounded-brand bg-tint px-6 py-16 sm:mx-8 sm:px-12 xl:mx-auto">
        <p className="text-xs font-medium text-fg-secondary">
          Your data, your server
        </p>
        <p className="display max-w-[22ch] text-[36px] text-balance sm:text-[48px]">
          One small Go binary and a SQLite file.{" "}
          <em>Nothing shared with anyone.</em>
        </p>
        <div className="flex flex-wrap gap-3">
          {demoURL && (
            <Button asChild size="lg" className="group">
              <a
                href={demoURL}
                data-mlz-event="demo-open"
                data-mlz-event-position="closing"
              >
                Try the live demo
                <ArrowRight className="transition-transform group-hover:translate-x-0.5" />
              </a>
            </Button>
          )}
          <Button asChild size="lg" variant={demoURL ? "outline" : "default"}>
            <a href={REPO}>
              <GitHubIcon />
              Get it on GitHub
            </a>
          </Button>
          <Button asChild size="lg" variant="outline">
            <a href={`${DOCS}/README.md`}>Read the docs</a>
          </Button>
        </div>
      </div>
    </section>
  )
}
