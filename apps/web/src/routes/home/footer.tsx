import { DOCS, REPO } from "./links"

export function Footer() {
  return (
    <footer className="border-t">
      <div className="mx-auto flex max-w-[1200px] flex-wrap items-center justify-between gap-x-6 gap-y-2 px-4 py-6 text-[11px] text-fg-muted sm:px-8">
        <span>
          mlz<span className="text-accent-deep">.</span> analytics —
          self-hosted, open source
        </span>
        <nav aria-label="Footer" className="flex flex-wrap gap-x-4 gap-y-1">
          <a href={`${DOCS}/README.md`} className="hover:text-fg">
            Docs
          </a>
          <a href={`${DOCS}/privacy.md`} className="hover:text-fg">
            Privacy
          </a>
          <a href={`${REPO}/blob/main/CHANGELOG.md`} className="hover:text-fg">
            Changelog
          </a>
          <a href={REPO} className="hover:text-fg">
            GitHub
          </a>
        </nav>
        <span>IP geolocation by DB-IP (CC BY 4.0)</span>
      </div>
    </footer>
  )
}
