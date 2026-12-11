import type { ReactNode } from 'react'
import { Tip } from './info'

/** Picking one of a few: a segmented control, a tab bar, a reporting window. */

/**
 * A segmented control: one bordered group, divided into options.
 *
 * The group carries the boundary rather than each option, which is what keeps a
 * row of three from looking like three separate buttons — and means the
 * unselected options are still visibly part of a control at rest.
 */
export function Segmented<T extends string>({
  options,
  value,
  onChange,
  label,
  size = 'sm',
}: {
  options: { id: T; label: string; content: ReactNode }[]
  value: T
  onChange: (id: T) => void
  label: string
  /** md is the app bar's 40px, beside its other controls. */
  size?: 'sm' | 'md'
}) {
  return (
    <div
      role="radiogroup"
      aria-label={label}
      className="inline-flex overflow-hidden rounded-md3-full border border-outline"
    >
      {options.map((o, i) => (
        <Tip key={o.id} tip={o.label}>
          <button
            type="button"
            role="radio"
            aria-checked={value === o.id}
            onClick={() => onChange(o.id)}
            className={`state-layer grid ${size === 'md' ? 'h-10 min-w-10' : 'h-8 min-w-8'} place-items-center px-3 text-xs font-medium ${
              i > 0 ? 'border-l border-outline' : ''
            } ${
              value === o.id
                ? 'bg-secondary-container text-on-secondary-container'
                : 'text-on-surface-variant'
            }`}
          >
            {o.content}
          </button>
        </Tip>
      ))}
    </div>
  )
}

/**
 * A secondary tab bar, for choosing which view of one screen to look at.
 *
 * A smaller sibling of the app's own nav rather than a second copy of it: the
 * same underline, but two thirds the type, half the padding and a thinner
 * marker, so it reads as subordinate to the tab that got you here instead of
 * competing with it.
 *
 * Buttons rather than links, because this picks a view inside a screen and the
 * hash already belongs to the screen.
 *
 * `aside` rides at the right of the same rule — an action that belongs to the
 * selected view, with the border still running the full width behind it.
 */
export function SubNav<T extends string>({
  options,
  value,
  onChange,
  label,
  aside,
}: {
  options: { id: T; label: string }[]
  value: T
  onChange: (id: T) => void
  label: string
  aside?: ReactNode
}) {
  return (
    <div className="-mx-1 overflow-x-auto px-1">
      <div
        role="tablist"
        aria-label={label}
        className="flex w-full min-w-max items-center gap-1 border-b border-outline-variant"
      >
        {options.map((o) => (
          <button
            key={o.id}
            type="button"
            role="tab"
            aria-selected={value === o.id}
            onClick={() => onChange(o.id)}
            // 14px, not 12. These are the primary navigation of the screen
            // they sit on — the thing you read to decide where to go — and at
            // text-xs they were set smaller than the table rows underneath
            // them, which inverts the hierarchy: the labels mattered more and
            // looked like a footnote.
            className={`state-layer relative rounded-t-md3-s px-3.5 py-2.5 text-sm font-medium whitespace-nowrap ${
              value === o.id ? 'text-primary' : 'text-on-surface-variant'
            }`}
          >
            {o.label}
            {value === o.id && (
              <span className="absolute inset-x-1 bottom-0 h-[2px] rounded-t-full bg-primary" />
            )}
          </button>
        ))}
        {aside !== undefined && <div className="ml-auto pb-1 pl-4">{aside}</div>}
      </div>
    </div>
  )
}

/**
 * One of a few, as cards: a title and a line saying what it means, which a
 * select's menu hides until it is opened. For a choice the reader has to
 * understand to make (how an account signs in, where a session lands), not
 * for one picked from a long list.
 *
 * A radio group: the selected card takes the secondary container and a
 * check, the others stay tiles. Arrow keys move between them as in any
 * radio group; the group is one tab stop.
 */
export function ChoiceCards<T extends string>({
  options,
  value,
  onChange,
  label,
  disabled = false,
  columns = 2,
}: {
  options: { id: T; title: ReactNode; description?: ReactNode }[]
  value: T
  onChange: (id: T) => void
  /** Names the group to assistive technology; the card's title says it on screen. */
  label: string
  disabled?: boolean
  /** How many side by side on a wide screen; one on a phone. */
  columns?: 2 | 3 | 4
}) {
  const cols = { 2: 'sm:grid-cols-2', 3: 'sm:grid-cols-3', 4: 'sm:grid-cols-2 lg:grid-cols-4' }[columns]
  // As a radio group does: the arrow picks the neighbour and focus follows it.
  const move = (from: HTMLElement, at: number, step: number) => {
    const to = (at + step + options.length) % options.length
    const next = options[to]
    if (next === undefined) return
    onChange(next.id)
    ;(from.parentElement?.children[to] as HTMLElement | undefined)?.focus()
  }
  return (
    <div role="radiogroup" aria-label={label} className={`grid grid-cols-1 gap-2 ${cols}`}>
      {options.map((o, i) => {
        const on = o.id === value
        return (
          <button
            key={o.id}
            type="button"
            role="radio"
            aria-checked={on}
            disabled={disabled}
            tabIndex={on || (i === 0 && !options.some((x) => x.id === value)) ? 0 : -1}
            onClick={() => onChange(o.id)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowDown' || e.key === 'ArrowRight') {
                e.preventDefault()
                move(e.currentTarget, i, 1)
              } else if (e.key === 'ArrowUp' || e.key === 'ArrowLeft') {
                e.preventDefault()
                move(e.currentTarget, i, -1)
              }
            }}
            className={`state-layer flex items-start gap-3 rounded-md3-l border px-4 py-3 text-left transition-colors disabled:pointer-events-none disabled:opacity-40 ${
              on
                ? 'border-primary bg-secondary-container text-on-secondary-container'
                : 'border-transparent bg-surface-lowest text-on-surface'
            }`}
          >
            <span
              aria-hidden
              className={`mt-0.5 grid size-5 shrink-0 place-items-center rounded-full border-2 ${
                on ? 'border-primary' : 'border-outline'
              }`}
            >
              {on && <span className="size-2.5 rounded-full bg-primary" />}
            </span>
            <span className="min-w-0">
              <span className="block text-sm font-medium">{o.title}</span>
              {o.description !== undefined && (
                <span className={`mt-0.5 block text-xs leading-relaxed ${on ? 'opacity-80' : 'text-on-surface-variant'}`}>
                  {o.description}
                </span>
              )}
            </span>
          </button>
        )
      })}
    </div>
  )
}
