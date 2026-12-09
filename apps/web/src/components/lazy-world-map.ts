import { lazy } from "react"

export const loadWorldMap = () => import("@/components/world-map")

/** The map is the largest chunk of the dashboard, so it loads on its own. */
export const WorldMap = lazy(() =>
  loadWorldMap().then((module) => ({ default: module.WorldMap }))
)
