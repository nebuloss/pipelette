import { useRef, type ReactNode } from 'react'
import { useFitHeight } from './fit'
import { Tip } from './info'
import { rowClick } from './link'

/**
 * A table, as claudication draws its logs: white on the card, ruled rows,
 * headings in small capitals on a tinted band, light column rules. `cap`
 * bounds the height and pins the heading, for a log that grows without
 * limit. Copied from claudication's primitives/table.tsx, without the
 * sorting, resizing and heading menus it has and these tables do not need.
 */
export function Table({
  head,
  children,
  cap = false,
  dense = false,
}: {
  /**
   * The headings; `{ label, align: 'end' }` for a column of figures,
   * `shrink` for one as narrow as its content (a date, a level).
   */
  head: (string | { label: string; align?: 'end'; shrink?: boolean })[]
  children: ReactNode
  cap?: boolean
  /**
   * A log's layout: tight rows, and the table as wide as its box, so the
   * columns not shrunk take the rest and wrap, instead of widening it.
   */
  dense?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  // On a screen that does not scroll (FitContext), a capped table ends at
  // the window's bottom instead of at 36rem.
  const fit = useFitHeight(box)
  return (
    <div
      ref={box}
      style={cap && fit !== undefined ? { maxHeight: fit } : undefined}
      className={`isolate ${cap ? `${fit === undefined ? 'max-h-[36rem]' : ''} overflow-auto` : 'overflow-x-auto'} rounded-md3-l bg-surface-lowest ring-1 ring-outline-variant/60`}
    >
      <table className={`w-full ${dense ? '[&>tbody>tr>td]:py-1 [&>thead>tr>th]:py-2' : 'min-w-max'} text-sm [&_td]:align-middle [&>tbody>tr>td]:border-r [&>tbody>tr>td]:border-outline-variant/50 [&>tbody>tr>td:last-child]:border-r-0 [&>thead>tr>th]:border-r [&>thead>tr>th]:border-outline-variant/50 [&>thead>tr>th:last-child]:border-r-0`}>
        <thead>
          <tr>
            {head.map((h, i) => {
              const col: { label: string; align?: 'end'; shrink?: boolean } = typeof h === 'string' ? { label: h } : h
              return (
                <th
                  key={col.label === '' ? `blank-${i}` : col.label}
                  className={`bg-surface-container px-3 py-2.5 text-[11px] font-semibold tracking-wider text-on-surface-variant uppercase first:pl-5 last:pr-5 ${
                    col.align === 'end' ? 'text-right' : 'text-left'
                  } ${col.shrink === true ? 'w-px whitespace-nowrap' : ''} ${cap ? 'sticky top-0 z-10' : ''}`}
                >
                  {col.label}
                </th>
              )
            })}
          </tr>
        </thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  )
}

/** A table row, ruled under; `onClick` makes the whole row the target, `selected` tints it. */
export function Tr({
  children,
  onClick,
  selected = false,
}: {
  children: ReactNode
  onClick?: () => void
  selected?: boolean
}) {
  return (
    <tr
      onClick={onClick !== undefined ? rowClick(onClick) : undefined}
      // The keyboard's way to the same: a tab stop, Enter or Space.
      tabIndex={onClick !== undefined ? 0 : undefined}
      onKeyDown={
        onClick !== undefined
          ? (e) => {
              if (e.target !== e.currentTarget || (e.key !== 'Enter' && e.key !== ' ')) return
              e.preventDefault()
              onClick()
            }
          : undefined
      }
      className={`border-b border-outline-variant/50 transition-colors last:border-0 hover:bg-surface-low ${
        onClick !== undefined ? 'state-layer cursor-pointer focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-primary' : ''
      } ${selected ? 'bg-primary-container/25 hover:bg-primary-container/35' : ''}`}
    >
      {children}
    </tr>
  )
}

/** What a selected row unfolds: one cell across the table, tinted like its row. */
export function TrDetail({ colSpan, children }: { colSpan: number; children: ReactNode }) {
  return (
    <tr className="border-b border-outline-variant/50 bg-primary-container/25 last:border-0">
      <td colSpan={colSpan} className="px-5 pt-1 pb-4">
        {children}
      </td>
    </tr>
  )
}

/**
 * A table cell: `muted` for a secondary column, `nums` for figures, `nowrap`
 * for a value kept on one line, `mono` for an identifier, `align="end"` for a
 * figure against the right edge; `title` is its hover, the whole value.
 */
export function Td({
  children,
  muted = false,
  nums = false,
  nowrap = false,
  mono = false,
  title,
  align,
  colSpan,
  truncate = false,
}: {
  children?: ReactNode
  /** One line, cut with an ellipsis: the column takes the room the others leave. */
  truncate?: boolean
  muted?: boolean
  nums?: boolean
  nowrap?: boolean
  mono?: boolean
  title?: ReactNode
  align?: 'end'
  colSpan?: number
}) {
  return (
    <td
      colSpan={colSpan}
      className={`px-3 py-2.5 first:pl-5 last:pr-5 ${muted ? 'text-on-surface-variant' : ''} ${nums ? 'tabular-nums' : ''} ${
        nowrap ? 'whitespace-nowrap' : ''
      } ${align === 'end' ? 'text-right' : ''} ${truncate ? 'w-full max-w-0' : ''}`}
    >
      <Tip tip={title} block>
        {truncate ? (
          <div className={`truncate ${mono ? 'font-mono text-xs' : ''}`}>{children}</div>
        ) : mono ? (
          <span className="font-mono text-xs">{children}</span>
        ) : (
          children
        )}
      </Tip>
    </td>
  )
}
