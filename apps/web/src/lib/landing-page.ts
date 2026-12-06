/** Whether / is the landing page rather than a sign-in page (LANDING_PAGE); see index.html. */
export function hasLandingPage(): boolean {
  const meta = document.querySelector<HTMLMetaElement>(
    'meta[name="landing-page"]'
  )
  return meta?.content === "on"
}
