import { ArrowDown, ArrowUp, Search } from "lucide-react"
import { type ReactNode, useEffect, useMemo, useState } from "react"

import { Delta } from "@/components/delta"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import type { BreakdownRow, Dimension } from "@/lib/api"
import { DIMS, formatValue } from "@/lib/dims"
import {
  change,
  formatDuration,
  formatNumber,
  formatPercent,
} from "@/lib/format"
import { cn } from "@/lib/utils"

type SortKey =
  | "value"
  | "visitors"
  | "change"
  | "visits"
  | "count"
  | "bounce_rate"
  | "avg_duration"

type Column = {
  key: SortKey
  label: string
  get: (row: BreakdownRow) => number | string | null
  render: (row: BreakdownRow) => ReactNode
  hideBelow?: "sm" | "md" | "lg"
}

type Sort = { key: SortKey; desc: boolean }

const DEFAULT_SORT: Sort = { key: "visitors", desc: true }

const HIDE_BELOW = {
  sm: "max-sm:hidden",
  md: "max-md:hidden",
  lg: "max-lg:hidden",
}

const SKELETON_ROWS = 10
/** The rank, value and share columns, which are not in `columns`. */
const FIXED_COLUMNS = 3

/** The metric columns this table has: change only with a comparison, the rest only with full metrics. */
function metricColumns({
  countLabel,
  compare,
  full,
}: {
  countLabel: string
  compare: boolean
  full: boolean
}): Column[] {
  const columns: Column[] = [
    {
      key: "visitors",
      label: "Visitors",
      get: (row) => row.visitors,
      render: (row) => (
        <span className="font-medium text-fg">
          {formatNumber(row.visitors)}
        </span>
      ),
    },
  ]
  if (compare) {
    columns.push({
      key: "change",
      label: "Change",
      // A value with no baseline is new: the biggest rise there is.
      get: (row) =>
        change(row.visitors, row.previous_visitors ?? 0) ?? Infinity,
      render: (row) => (
        <Delta
          plain
          current={row.visitors}
          previous={row.previous_visitors ?? 0}
        />
      ),
    })
  }
  if (full) {
    columns.push({
      key: "visits",
      label: "Visits",
      get: (row) => row.visits ?? 0,
      render: (row) => formatNumber(row.visits ?? 0),
      hideBelow: "sm",
    })
  }
  // For visit-attributed dimensions count is visits, already a column.
  const countIsVisits = countLabel === "Visits"
  if (!countIsVisits) {
    columns.push({
      key: "count",
      label: countLabel,
      get: (row) => row.count,
      render: (row) => formatNumber(row.count),
      hideBelow: "sm",
    })
  }
  if (full) {
    columns.push(
      {
        key: "bounce_rate",
        label: "Bounce",
        get: (row) => row.bounce_rate ?? 0,
        render: (row) => formatPercent(row.bounce_rate ?? 0),
        hideBelow: "md",
      },
      {
        key: "avg_duration",
        label: "Duration",
        get: (row) => row.avg_duration ?? 0,
        render: (row) => formatDuration(row.avg_duration ?? 0),
        hideBelow: "md",
      }
    )
  }
  return columns
}

function matchesSearch(dim: Dimension, row: BreakdownRow, needle: string) {
  if (!needle) return true
  if (row.value.toLowerCase().includes(needle)) return true
  return formatValue(dim, row.value).toLowerCase().includes(needle)
}

/** Sorts by the chosen column; ties, and a column that is gone, fall back to visitors. */
function sortRows(
  rows: BreakdownRow[],
  dim: Dimension,
  sort: Sort,
  columns: Column[]
): BreakdownRow[] {
  const column = columns.find((c) => c.key === sort.key)
  const sortValue =
    sort.key === "value"
      ? (row: BreakdownRow) => formatValue(dim, row.value).toLowerCase()
      : (column?.get ?? ((row: BreakdownRow) => row.visitors))
  return [...rows].sort((a, b) => {
    const x = sortValue(a)
    const y = sortValue(b)
    if (x === y) return b.visitors - a.visitors
    if (x === null) return 1
    if (y === null) return -1
    const ascending = x < y ? -1 : 1
    return sort.desc ? -ascending : ascending
  })
}

function emptyMessage(searching: boolean | undefined, search: string) {
  if (searching) return "Searching…"
  if (search) return "No matches"
  return "Nothing in this period"
}

/**
 * The full report: every value with visitors, change, visits, page views or
 * events, bounce rate and visit duration. Sortable and searchable; clicking a
 * row opens its detail sheet.
 */
export function DataTable({
  dim,
  rows,
  loading,
  total,
  onOpen,
  canLoadMore,
  onLoadMore,
  search: searchProp,
  onSearch,
  searching,
}: {
  dim: Dimension
  rows?: BreakdownRow[]
  loading?: boolean
  total?: number
  onOpen?: (row: BreakdownRow) => void
  canLoadMore?: boolean
  onLoadMore?: () => void
  /** Controlled search text, for a parent that also searches on the server. */
  search?: string
  onSearch?: (search: string) => void
  /** A search is still running elsewhere, so no matches yet is not the answer. */
  searching?: boolean
}) {
  const [chosenSort, setSort] = useState<Sort>(DEFAULT_SORT)
  const [ownSearch, setOwnSearch] = useState("")
  const search = searchProp ?? ownSearch
  const setSearch = onSearch ?? setOwnSearch
  const info = DIMS[dim]
  const compare = rows?.some((row) => row.previous_visitors !== undefined)
  const full = rows?.some((row) => row.visits !== undefined)
  const maxVisitors = Math.max(1, ...(rows ?? []).map((row) => row.visitors))

  const columns = metricColumns({
    countLabel: info.countLabel,
    compare: compare === true,
    full: full === true,
  })
  const columnCount = columns.length + FIXED_COLUMNS
  const sortColumnExists =
    chosenSort.key === "value" ||
    columns.some((column) => column.key === chosenSort.key)
  const sort = sortColumnExists ? chosenSort : DEFAULT_SORT

  // Otherwise a comparison switched off and on again would bring the old sort back.
  useEffect(() => {
    if (!sortColumnExists) setSort(DEFAULT_SORT)
  }, [sortColumnExists])

  // columns is derived from rows and dim, which are already dependencies.
  // biome-ignore lint/correctness/useExhaustiveDependencies: see above
  const sorted = useMemo(() => {
    const needle = search.trim().toLowerCase()
    const matching = (rows ?? []).filter((row) =>
      matchesSearch(dim, row, needle)
    )
    return sortRows(matching, dim, sort, columns)
  }, [rows, search, sort, dim])

  const toggleSort = (key: SortKey) =>
    setSort((current) => {
      if (current.key === key) return { key, desc: !current.desc }
      return { key, desc: key !== "value" }
    })

  return (
    <div className="flex flex-col">
      <div className="flex items-center justify-between gap-3 border-b px-4 py-2.5">
        <div className="relative w-full max-w-64">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-fg-muted" />
          <Input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder={`Search ${info.plural.toLowerCase()}…`}
            aria-label={`Search ${info.plural.toLowerCase()}`}
            className="h-7 pl-8 text-xs"
          />
        </div>
        <span role="status" className="tnum shrink-0 text-xs text-fg-muted">
          {rows ? `${formatNumber(sorted.length)} rows` : ""}
        </span>
      </div>
      <Table>
        <TableHeader className="sticky top-0 z-10 bg-surface">
          <TableRow className="hover:bg-transparent">
            <TableHead className="w-10 pl-4 text-right">#</TableHead>
            <SortHead
              label={info.label}
              active={sort.key === "value"}
              desc={sort.desc}
              onClick={() => toggleSort("value")}
              className="w-full"
            />
            {columns.map((column) => (
              <SortHead
                key={column.key}
                label={column.label}
                active={sort.key === column.key}
                desc={sort.desc}
                onClick={() => toggleSort(column.key)}
                className={cn(
                  "text-right",
                  column.hideBelow && HIDE_BELOW[column.hideBelow]
                )}
                right
              />
            ))}
            <TableHead className="pr-4 text-right max-sm:hidden">
              Share
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {loading || !rows
            ? Array.from({ length: SKELETON_ROWS }, (_, i) => (
                <TableRow key={i}>
                  <TableCell colSpan={columnCount} className="px-4">
                    <Skeleton className="h-5" />
                  </TableCell>
                </TableRow>
              ))
            : sorted.map((row, i) => (
                <DataRow
                  key={row.value}
                  rank={i + 1}
                  dim={dim}
                  row={row}
                  columns={columns}
                  maxVisitors={maxVisitors}
                  total={total}
                  onOpen={onOpen}
                />
              ))}
          {rows && sorted.length === 0 && (
            <TableRow className="hover:bg-transparent">
              <TableCell
                colSpan={columnCount}
                className="py-12 text-center text-xs text-fg-muted"
              >
                {emptyMessage(searching, search)}
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </Table>
      {canLoadMore && (
        <div className="flex justify-center border-t p-3">
          <Button variant="outline" size="sm" onClick={onLoadMore}>
            Show more
          </Button>
        </div>
      )}
    </div>
  )
}

function DataRow({
  rank,
  dim,
  row,
  columns,
  maxVisitors,
  total,
  onOpen,
}: {
  rank: number
  dim: Dimension
  row: BreakdownRow
  columns: Column[]
  maxVisitors: number
  total?: number
  onOpen?: (row: BreakdownRow) => void
}) {
  const label = formatValue(dim, row.value)
  const isEmpty = row.value === ""
  return (
    // The row stays a row for screen readers; the value cell holds the real
    // button, and clicking anywhere on the row is a mouse shortcut for it.
    <TableRow
      onClick={onOpen ? () => onOpen(row) : undefined}
      className={cn(
        "tnum text-xs",
        onOpen && "cursor-pointer has-focus-visible:bg-accent"
      )}
    >
      <TableCell className="pl-4 text-right text-fg-muted">{rank}</TableCell>
      <TableCell className="max-w-0">
        <div className="relative flex h-6 items-center">
          <span
            aria-hidden
            className="absolute inset-y-0 left-0 rounded-[4px] bg-violet/12"
            style={{ width: `${(row.visitors / maxVisitors) * 100}%` }}
          />
          {onOpen ? (
            <button
              type="button"
              onClick={(event) => {
                event.stopPropagation()
                onOpen(row)
              }}
              className={cn(
                "relative truncate px-2 text-left focus-visible:-outline-offset-2",
                isEmpty && "text-fg-muted"
              )}
              title={label}
            >
              {label}
            </button>
          ) : (
            <span
              className={cn(
                "relative truncate px-2",
                isEmpty && "text-fg-muted"
              )}
              title={label}
            >
              {label}
            </span>
          )}
        </div>
      </TableCell>
      {columns.map((column) => (
        <TableCell
          key={column.key}
          className={cn(
            "text-right text-fg-secondary",
            column.hideBelow && HIDE_BELOW[column.hideBelow]
          )}
        >
          {column.render(row)}
        </TableCell>
      ))}
      <TableCell className="pr-4 text-right text-fg-muted max-sm:hidden">
        {total ? formatPercent(row.visitors / total) : "–"}
      </TableCell>
    </TableRow>
  )
}

function SortHead({
  label,
  active,
  desc,
  onClick,
  className,
  right,
}: {
  label: string
  active: boolean
  desc: boolean
  onClick: () => void
  className?: string
  right?: boolean
}) {
  const Icon = desc ? ArrowDown : ArrowUp
  const direction = desc ? "descending" : "ascending"
  return (
    <TableHead
      className={cn("whitespace-nowrap", className)}
      aria-sort={active ? direction : undefined}
    >
      <button
        type="button"
        onClick={onClick}
        className={cn(
          "inline-flex items-center gap-1 transition-colors hover:text-fg",
          right && "flex-row-reverse",
          active && "text-fg"
        )}
      >
        {label}
        <Icon className={cn("size-3", active ? "opacity-100" : "opacity-0")} />
      </button>
    </TableHead>
  )
}
