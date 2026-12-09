import { PERIODS, type Period } from "@/lib/period"

/** True when a key press is meant for a text field, menu or dialog. */
export function isTyping(e: KeyboardEvent): boolean {
  const t = e.target
  return (
    t instanceof HTMLElement &&
    (t.isContentEditable ||
      t.closest(
        "input, textarea, select, [role=dialog], [role=alertdialog], [role=menu], [role=listbox]"
      ) !== null)
  )
}

const OFF_KEY = "mlz_single_keys_off"

/** Whether single-key shortcuts are on. Speech input and shaky hands can press them by accident. */
export function singleKeysOn(): boolean {
  try {
    return localStorage.getItem(OFF_KEY) === null
  } catch {
    return true
  }
}

export function setSingleKeys(on: boolean) {
  try {
    if (on) localStorage.removeItem(OFF_KEY)
    else localStorage.setItem(OFF_KEY, "1")
  } catch {
    // storage unavailable: they stay on
  }
}

/** True when a key press is not a single-key shortcut: they are off, or it is part of something else. */
export function ignoresSingleKey(e: KeyboardEvent): boolean {
  return e.metaKey || e.ctrlKey || e.altKey || isTyping(e) || !singleKeysOn()
}

/** Single-key period shortcuts, in the order the period picker lists them. */
export const PERIOD_KEYS: Record<Period, string> = {
  today: "T",
  yesterday: "Y",
  "7d": "7",
  "30d": "3",
  month: "M",
  last_month: "L",
  "12m": "A",
}

/** Every keyboard shortcut, for the help dialog. */
export const SHORTCUTS: { group: string; keys: string[]; label: string }[] = [
  {
    group: "General",
    keys: ["⌘", "K"],
    label: "Search views, sites and actions",
  },
  { group: "General", keys: ["?"], label: "Show keyboard shortcuts" },
  { group: "General", keys: ["⌘", "B"], label: "Toggle the sidebar" },
  { group: "General", keys: ["D"], label: "Toggle dark mode" },
  { group: "Dashboard", keys: ["X"], label: "Toggle the comparison" },
  ...(Object.keys(PERIOD_KEYS) as Period[]).map((p) => ({
    group: "Period",
    keys: [PERIOD_KEYS[p]],
    label: PERIODS[p],
  })),
]
