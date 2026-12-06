# Plan: a landing page that feels finished

The landing page at analytics.mlz.no has the right content and a brand worth keeping: warm paper
and ink, one violet, Geist, honest copy. What lets it down is the finish. The motion is barely
there and stops after the first screen, hover effects speak three different languages, the hero
shows a hand-drawn mock instead of the real product, and eight sections in the same layout make
the page read like documentation. This plan keeps the content and the brand and makes every
part of the page behave the same way.

Status: PR 1–4 built together on `feat/landing-polish` for review and fine-tuning; PR 5 waits
for the open questions. Tick the boxes as the work lands; where the build departed from the plan,
the item says so.

## What is wrong today

Found by reading `apps/web/src/routes/home/` and `index.css`, and by filming production
(1440×900 and 390×844, light and dark, December 2026).

### Motion

1. **The first screen arrives twice.** `#root` is empty until the bundle has run, so the page is
   blank for the first few hundred milliseconds; then the hero starts a 600 ms fade. At 450 ms
   after navigation the headline is still half transparent. The headline is the largest element
   on the screen, so hiding it also delays Largest Contentful Paint.
2. **The stagger is too tight to read as a sequence.** `.rise` delays each element by 40 ms and
   moves it 6 px, so the whole column fades in as one block that looks blurred rather than
   choreographed. The badge has no `--i`, and the dashboard preview, the biggest thing on the
   screen, fades together with the facts.
3. **Nothing moves below the hero.** Seven sections appear fully static, so the page feels alive
   for one screen and then stops. That is the "not carried through" feeling.
4. **Three hover languages.** Buttons get the brand's offset shadow and lift 2 px; the preview
   card lifts 2 px and turns its border violet; card links underline; nav links only change
   colour; cards themselves do nothing. Nothing tells the visitor what is clickable.
5. **Transitions override each other.** `.landing [data-slot="button"]` replaces the base
   button transition and drops `color` and `border-color`, so colours snap while the shadow
   eases.
6. **The theme switch is a hard cut.** `ThemeProvider` turns transitions off while it changes
   the theme, so the whole page flips in one frame.
7. **The FAQ snaps open** and uses the browser's default disclosure triangle.
8. **Anchor links jump.** "How it works" and "Self-host" scroll instantly, and the header is
   not sticky, so the navigation is gone after the first screen.

Reduced motion is already handled well: the global rule in `index.css` turns every animation
off. Keep it.

### Front and finish

1. **The hero shows a drawing, not the product.** `dashboard-preview.tsx` is a mock with three
   numbers, a polyline and three bars. The real dashboard is richer and better looking, and its
   numbers do not match the mock's "Nordlys Coffee". A page titled "Honest numbers" should show
   the real thing.
2. **Eight sections, one template.** Every section is a title on the left and content on the
   right, with the same 48 px headline and a violet `<em>`. The page is about 5,900 px tall on a
   desktop and 10,900 px on a phone, and nothing changes rhythm. The violet word appears in every
   headline, so it no longer stands out.
3. **Text is sized for the dashboard, not for reading.** `body` is 13 px and most landing copy is
   `text-sm` (14 px). Marketing copy at this width wants 15–17 px.
4. **Small alignment faults.** In the facts strip, labels that wrap to two lines push their
   numbers up, so "0" and "1" sit lower than "< 1.1 KB" and "MIT".
5. **The header is thin on a phone.** Below `md` only Live demo, GitHub, theme and Sign in stay;
   there is no way to reach the sections. "Sign in" is shown to every visitor, though only
   allowlisted users can use it.
6. **Nothing to show when shared.** `index.html` has no description and no Open Graph image, and
   it carries `noindex` (as does the `X-Robots-Tag` header). A link to the page in Slack or on
   social media shows a bare title. `theme-color` is the dashboard's colour, not the landing's.

## Decisions

- **Keep the brand, the content and the structure of the code.** Colours, Geist, the offset
  shadow on buttons and the copy stay. Sections stay one component each in `routes/home/`.
- **No new dependency.** Motion is CSS plus one small `IntersectionObserver` hook. No Framer
  Motion or GSAP: the page needs a handful of entrances and hovers, not a timeline engine, and the
  dashboard bundle should not grow for the landing page.
- **One motion system, written down.** Durations, distances, easing and stagger are tokens in
  `index.css`, and every animated element on the page uses them. A new section gets motion by
  adding an attribute, not by writing CSS.
- **Motion explains, it does not decorate.** Each animation shows something true: the page view
  travelling through the four steps, the IP address being struck out, yesterday's salt being
  deleted, a chart line drawing its period. No parallax, no floating blobs, no looping effects.
- **Scroll reveals are triggered once, by `IntersectionObserver`.** CSS scroll-driven
  animations (`animation-timeline: view()`) would need no script, but they are not yet in every
  browser this page should look right in (Firefox shipped them behind a flag at the time of
  writing), and a reveal that never fires hides content. Revisit when they are Baseline.
- **Content is never hidden without a way back.** A reveal starts from `opacity: 0` only when
  the hook has run; with no JavaScript, reduced motion or an observer error, everything is simply
  visible. The `h1` is never hidden.
- **Real screenshots, generated.** The hero shows images of the real demo dashboard, taken by
  `bun run screenshots` from a seeded server, in light and dark. They cannot drift from the
  product, because they are regenerated the same way as the README images. They show the last 30
  whole days, so today's half-filled day never makes the lines drop, and the browser encodes them
  as WebP, so no image tool is needed.
- **Progressive enhancement for the new CSS.** `::details-content` with `interpolate-size` for
  the FAQ, and the View Transitions API for the theme switch, are used where they exist; other
  browsers get today's instant behaviour.

## The motion system

Tokens, added to `index.css` next to `--ease`:

| Token | Value | Used for |
|---|---|---|
| `--motion-fast` | 150 ms | hover and press: colour, border, shadow |
| `--motion-base` | 240 ms | small state changes: FAQ, menu, theme |
| `--motion-enter` | 560 ms | entrances: hero and scroll reveals |
| `--motion-distance` | 14 px | how far an entering element travels |
| `--motion-stagger` | 80 ms | delay between siblings in one group |
| `--ease-out` | `cubic-bezier(0.16, 1, 0.3, 1)` | entrances: fast start, long settle |
| `--ease` (existing) | `cubic-bezier(0.2, 0.7, 0.2, 1)` | hover and state changes |

Rules:

- **Entrances** move up by `--motion-distance` and fade from 0 to 1 over `--motion-enter` with
  `--ease-out`. Only `opacity` and `transform` animate, so nothing reflows.
- **Stagger** is at most five steps (`--i` 0–4); anything after that enters with the last step,
  so a long grid never takes more than about a second.
- **Hover** has one language and nothing moves: a button changes colour (the main one turns
  violet, an outline one darkens its border) and only its arrow slides 2 px; anything clickable that is a card gets `border-strong`, `surface-2` and its arrow moves
  2 px; text links underline. All over `--motion-fast`. Non-clickable cards do not react.
- **No offset shadow on buttons.** It lifted the button 2 px on hover, which made the content
  around it jump under the pointer; Martin found it unfinished.
- **One main action in the hero:** the dev login locally, the live demo with `DEMO_URL`, sign-in
  with GitHub otherwise. Never two buttons to the same demo.
- **Reduced motion:** the existing global rule stays and the reveal hook skips the hidden start
  state.

## PR 1 – `fix(web): make the landing page's motion consistent`

The smallest change that removes most of the "unfinished" feeling.

- [x] Add the motion tokens to `index.css`, and use them in `.rise` and the landing button
      rules.
- [x] Hero entrance: badge, headline, lede, buttons, facts and preview get their own `--i` in
      reading order; the preview enters last and travels a little further. The `h1` starts at
      full opacity and only moves, so it is not held back from first paint.
- [x] Merge the landing button transition into the base one, so colour, border, shadow and
      translate all ease together. Add the `:active` press state.
- [x] One hover language (above): `Cards` with a link become one clickable card
      (`hover-lift`), `DashboardPreview` uses the same rule, nav links get an underline.
- [x] Facts strip: numbers aligned on one baseline, whatever the label length.
- [x] `scroll-behavior: smooth` on the landing page only, off under reduced motion; sticky
      header (backdrop blur, a border once scrolled) and `scroll-mt` that matches its height.
- [x] Tests: the existing e2e axe checks in both themes; a unit test for the facts layout is not
      worth it, a screenshot check is (PR 3).

## PR 2 – `feat(web): reveal the landing page's sections as they scroll in`

- [x] `useReveal` hook in `apps/web/src/hooks/`: one `IntersectionObserver` for the page,
      watching `[data-reveal]`, adding `data-revealed` once and then unobserving. Sets a
      `data-motion="ready"` on `.landing` only after it has started, so the hidden start state
      depends on it.
- [x] `Section` takes care of its own heading group; `Cards`, `RowTable` rows and `FlowSteps`
      stagger their children with `--i`.
- [x] Animations that tell the story, each once, each under a second:
      - How it works: the four steps light up in order, then the received request's lines are
        struck through and the stored row fills in.
      - Counting visitors: Tuesday's and Wednesday's salts get their strike-through one after
        the other; Thursday's stays.
      - Hero preview: dropped, the mock is gone (PR 3).
- [x] FAQ: own marker (a plus that turns into a minus), open and close animated with
      `::details-content` and `interpolate-size: allow-keywords` where supported.
- [x] Theme switch through `document.startViewTransition` where supported, a 240 ms cross-fade;
      elsewhere the change stays instant (and the body-only fade goes, since it causes the
      two-step flash).
- [x] Tests: a Playwright test that scrolls through the page and checks that every
      `[data-reveal]` is revealed (guards against a reveal that never fires); a Vitest test for
      `useReveal`, including that reduced motion hides nothing. The other e2e tests already run
      with reduced motion, so their axe checks cover that case.
- [x] The keyframes are `landing-enter` and `landing-slide`: `tw-animate-css` already owns
      `enter`, which the dashboard's dialogs and menus use.

## PR 3 – `feat(web): show the real dashboard on the landing page`

- [x] Extend `apps/web/scripts/screenshots.ts` to also write the landing images from the public
      seed (`seed -public`, Nordlys Coffee): overview, sources and events, light and dark, 2×,
      as WebP, into `apps/web/public/landing/`. Realtime was left out: what it shows depends on
      the hour the script runs.
- [x] Replace the mock in `DashboardPreview` with a `<picture>` that picks light or dark with the
      page's theme, with `width` and `height` set so nothing shifts while it loads. It stays a
      link into the demo when `DEMO_URL` is set.
- [x] The pictures are part of the hero rather than a section after it: headline and buttons on
      top, then the dashboard at full width with three view buttons (Overview, Sources, Events)
      and a caption, then the facts. On a phone it shows the numbers and the chart at twice the
      size instead of the whole screen. "Questions it answers" stays, since its cards link into
      the demo.
- [ ] A screenshot check of the landing page in both themes (`toHaveScreenshot` at the end of
      the reveal), so alignment faults like the facts strip are caught. Not done: baseline images
      differ between macOS and CI's Linux, so it needs a decision on where they are made.
- [x] Check the image weight: target under 150 KB per image. They are 95–125 KB, and only the
      one on screen is loaded.
- [x] docs/development.md: the landing images and when to regenerate them.

## PR 4 – `feat(web): tighten the landing page's sections and type`

- [ ] Order: hero, product (PR 3), how it works with counting visitors folded in as its last
      step, what is stored (the ten-row table behind a "See every field" disclosure, the
      "never stored" cards always visible), self-host, limits and FAQ side by side, closing call.
      Target: under 4,500 px on a desktop and 8,000 px on a phone. Now about 5,400 px and
      8,700 px (from 7,100 and 12,000): "What is stored" is gone, its "never stored" cards moved
      into how it works and its table left to docs/privacy.md; the flow steps, the counting
      cards and the self-host steps are gone, since the ledes and the code said the same; the
      dashboard questions are four. Counting visitors stays its own short section.
- [x] Vary the layout: full-width sections for the product and the closing call, the current
      two-column layout for the reading sections.
- [x] Type scale for the landing page: body copy 15–16 px, card text 15 px, headline sizes from
      a `clamp()` so they step smoothly between phone and desktop.
- [x] The violet `<em>` in at most three headlines: the hero, one section, the closing call.
- [x] Mobile header: a menu button opening the section links, built from the existing shadcn
      `Sheet`. "Sign in" moves to the footer when a demo is configured. The header is sticky and
      gets its background and border once the page scrolls.
- [ ] Copy pass: keep the facts, shorten the ledes to one sentence where they repeat the
      heading. Not done; left for the fine-tuning.
- [x] CHANGELOG line.

## PR 5 – `feat: let the landing page be shared and found`

Needs a decision from Martin first (see open questions).

- [x] `<meta name="description">`, Open Graph and Twitter tags, with the social preview image
      `bun run screenshots` already writes.
- [x] `theme-color` that follows the landing palette.
- [x] If the page should be indexed: drop `noindex` for `/` on `PUBLIC_URL`'s host only, and
      keep it on the dashboard routes, the `web.app` address and the demo. This touches
      `internal/web` and `internal/server`, so it also updates their tests and
      docs/reference/configuration.md.

## How it is verified

Each PR:

- `make verify` and `cd apps/web && bun run e2e` (axe in both themes is already there).
- The landing page filmed at 0, 150, 300, 600 and 1000 ms after navigation, and scrolled through,
  on desktop and phone, light and dark, before and after, attached to the PR.
- Reduced motion emulated: everything visible, nothing moves.
- Lighthouse on a production build: no layout shift (CLS 0), LCP no worse than today.
- The tracker size check is unaffected; the dashboard bundle size is reported in the PR.

## Open questions for Martin

1. **Real screenshots or a better mock in the hero?** Recommendation: real screenshots (PR 3).
   They show the product as it is and cannot drift, at the cost of an image download.
2. **Should analytics.mlz.no's landing page be indexed by search engines?** Today everything is
   `noindex`. Recommendation: index `/` on the public host only, since the repository is public
   and the page is the project's front door. Decided: yes. Firebase Hosting cannot tell its hosts apart,
   so a canonical link covers the `web.app` address.
3. **"Sign in" in the header for everyone?** Recommendation: only in the footer when a demo is
   configured, since visitors cannot use it.
4. **Pre-render the landing page into `index.html`?** It would remove the blank first moment
   entirely, but needs a build step or plugin (a new dependency). Recommendation: not now; PR 1
   makes the first paint fast enough without it. Revisit if Lighthouse disagrees.

## References

- WebKit, [A guide to scroll-driven animations with just CSS](https://webkit.org/blog/17101/a-guide-to-scroll-driven-animations-with-just-css/)
- Chrome, [Scroll-driven animations](https://developer.chrome.com/docs/css-ui/scroll-driven-animations)
  and [scroll-triggered animations](https://developer.chrome.com/blog/scroll-triggered-animations)
- Chrome, [Animate to height: auto](https://developer.chrome.com/docs/css-ui/animate-to-height-auto)
  and [More options for styling `<details>`](https://developer.chrome.com/blog/styling-details)
- MDN, [`interpolate-size`](https://developer.mozilla.org/docs/Web/CSS/Reference/Properties/interpolate-size)
- Landing Doctor, [teardown of plausible.io](https://landingdoctors.com/teardowns/plausible-io):
  a live demo linked from the hero lowers the cost of trying the product.
