import { DOCS, REPO } from "./links"

export function Footer() {
  return (
    <footer className="border-t">
      <div className="mx-auto flex max-w-[1200px] flex-wrap items-center justify-between gap-x-6 gap-y-3 px-4 py-8 text-sm text-fg-muted sm:px-8">
        <span>mlz analytics — self-hosted, open source</span>
        <nav aria-label="Footer" className="flex flex-wrap gap-x-5 gap-y-1">
          <a href={`${DOCS}/README.md`} className="link">
            Docs
          </a>
          <a href={`${DOCS}/privacy.md`} className="link">
            Privacy
          </a>
          <a href={`${REPO}/blob/main/CHANGELOG.md`} className="link">
            Changelog
          </a>
          <a href={REPO} className="link">
            GitHub
          </a>
        </nav>
        <span className="text-xs">IP geolocation by DB-IP (CC BY 4.0)</span>
      </div>
    </footer>
  )
}
