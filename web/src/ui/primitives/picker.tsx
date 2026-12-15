import { useEffect, useId, useMemo, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Button } from './button'
import { Note } from './info'
import { Modal } from './modal'

/**
 * One entry of a CatalogPicker. The domain builds them (LandingMenu,
 * TerminalMenu), in the order they are listed: those without a group
 * first, then each group's together, under its heading.
 */
export interface PickerItem {
  value: string
  title: string
  /** One short line under the title: what it is. */
  line?: string
  /** The heading it is listed under; none: at the top, before any heading. */
  group?: string
  /** Listed, and its details shown, but not chosen: `reason` says why. */
  disabled?: boolean
  reason?: string
  /** What the search box finds it by besides its title and line: its name, aliases. */
  keywords?: string[]
}

/** Whether an item has every word of the query in its title, line or keywords. */
export function matchesQuery(item: PickerItem, query: string): boolean {
  const words = query.toLowerCase().split(/\s+/).filter((w) => w !== '')
  if (words.length === 0) return true
  const text = [item.title, item.line ?? '', ...(item.keywords ?? [])].join(' ').toLowerCase()
  return words.every((w) => text.includes(w))
}

/** The visible items under their headings, in the order given. */
function sections<T extends PickerItem>(items: T[]): { group?: string; items: T[] }[] {
  const out: { group?: string; items: T[] }[] = []
  for (const it of items) {
    const last = out[out.length - 1]
    if (last !== undefined && last.group === it.group) last.items.push(it)
    else out.push({ group: it.group, items: [it] })
  }
  return out
}

/**
 * One choice from a catalog too rich for a select: an emulation, a terminal
 * type. The field shows the current choice, its title and short line, and
 * a button (`action`: "Select emulation") opening a dialog with the items
 * under their headings, a search box, and the details of the one
 * highlighted (`details`) beside the list.
 *
 * In the dialog focus stays in the search box (a combobox whose listbox is
 * the list, aria-activedescendant on the highlighted option): typing
 * filters; the arrows, Home and End move the highlight; Enter chooses it;
 * Escape clears the search, then closes. A click highlights, a double
 * click or "Select" chooses. Disabled items are listed and highlighted,
 * with their reason, but not chosen.
 */
export function CatalogPicker<T extends PickerItem>({
  label,
  action,
  title,
  searchLabel,
  items,
  value,
  onChange,
  details,
  disabled = false,
  empty,
}: {
  /** The field's label: "Emulation". */
  label: string
  /** The button's label: "Select emulation". */
  action: string
  /** The dialog's title; the action when absent. */
  title?: string
  /** The search box's placeholder and name: "Find an emulation". */
  searchLabel: string
  items: T[]
  value: string
  onChange: (value: string) => void
  /** What the details pane says of an item beyond its title, line and reason. */
  details?: (item: T) => ReactNode
  disabled?: boolean
  /** What the field says while nothing is chosen (value ''): "None yet". */
  empty?: string
}) {
  const [open, setOpen] = useState(false)
  const labelId = useId()
  const current = items.find((i) => i.value === value)
  return (
    <div
      role="group"
      aria-labelledby={labelId}
      className="flex w-full flex-wrap items-center gap-x-4 gap-y-2 rounded-md3-m border border-outline px-4 py-2.5 sm:max-w-[32rem]"
    >
      <div className="min-w-0 flex-1 basis-48">
        <div id={labelId} className="text-xs text-on-surface-variant">
          {label}
        </div>
        {current === undefined && value === '' && empty !== undefined ? (
          <div className="truncate text-sm text-on-surface-variant italic">{empty}</div>
        ) : (
          <div className="truncate text-sm text-on-surface">{current?.title ?? value}</div>
        )}
        {(current?.line ?? '') !== '' && (
          <div className="truncate text-xs text-on-surface-variant">{current?.line}</div>
        )}
      </div>
      <Button variant="outlined" size="sm" onClick={() => setOpen(true)} disabled={disabled}>
        {action}
      </Button>
      {open && (
        <CatalogPickerDialog
          title={title ?? action}
          label={label}
          searchLabel={searchLabel}
          items={items}
          value={value}
          details={details}
          onClose={() => setOpen(false)}
          onPick={(v) => {
            setOpen(false)
            if (v !== value) onChange(v)
          }}
        />
      )}
    </div>
  )
}

/**
 * CatalogPicker's dialog alone, for a choice opened from a link rather
 * than a field: `onPick` gets the item chosen, `onClose` a cancel.
 */
export function CatalogPickerDialog<T extends PickerItem>({
  title,
  label,
  searchLabel,
  items,
  value,
  details,
  onClose,
  onPick,
}: {
  title: string
  label: string
  searchLabel: string
  items: T[]
  value: string
  details?: (item: T) => ReactNode
  onClose: () => void
  onPick: (value: string) => void
}) {
  const [query, setQuery] = useState('')
  const [highlight, setHighlight] = useState(value)
  const id = useId()
  const visible = useMemo(() => items.filter((i) => matchesQuery(i, query)), [items, query])
  const groups = useMemo(() => sections(visible), [visible])
  const active = visible.find((i) => i.value === highlight) ?? visible[0]
  const optionId = (it: T) => `${id}-o${items.indexOf(it)}`

  useEffect(() => {
    if (active === undefined) return
    document.getElementById(optionId(active))?.scrollIntoView({ block: 'nearest' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active?.value])

  const pick = (it: T | undefined) => {
    if (it !== undefined && it.disabled !== true) onPick(it.value)
  }
  const move = (to: number) => {
    const it = visible[Math.max(0, Math.min(visible.length - 1, to))]
    if (it !== undefined) setHighlight(it.value)
  }
  const at = active === undefined ? -1 : visible.indexOf(active)
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault()
        move(at + 1)
        break
      case 'ArrowUp':
        e.preventDefault()
        move(at - 1)
        break
      case 'PageDown':
        e.preventDefault()
        move(at + 8)
        break
      case 'PageUp':
        e.preventDefault()
        move(at - 8)
        break
      case 'Home':
        if (query === '') {
          e.preventDefault()
          move(0)
        }
        break
      case 'End':
        if (query === '') {
          e.preventDefault()
          move(visible.length - 1)
        }
        break
      case 'Enter':
        e.preventDefault()
        pick(active)
        break
      case 'Escape':
        // The search first; the dialog closes on the next one.
        if (query !== '') {
          e.preventDefault()
          e.stopPropagation()
          setQuery('')
        }
        break
    }
  }

  return (
    <Modal title={title} onClose={onClose} size="xl">
      <div className="flex flex-col gap-3">
        <label className="relative block">
          <svg
            viewBox="0 0 24 24"
            aria-hidden
            className="pointer-events-none absolute top-1/2 left-3 size-5 -translate-y-1/2 fill-on-surface-variant"
          >
            <path d="M15.5 14h-.79l-.28-.27A6.47 6.47 0 0 0 16 9.5 6.5 6.5 0 1 0 9.5 16c1.61 0 3.09-.59 4.23-1.57l.27.28v.79l5 4.99L20.49 19zm-6 0C7.01 14 5 11.99 5 9.5S7.01 5 9.5 5 14 7.01 14 9.5 11.99 14 9.5 14" />
          </svg>
          <input
            type="search"
            role="combobox"
            aria-label={searchLabel}
            aria-expanded="true"
            aria-controls={`${id}-list`}
            aria-autocomplete="list"
            aria-activedescendant={active === undefined ? undefined : optionId(active)}
            aria-describedby={`${id}-details`}
            data-autofocus=""
            value={query}
            placeholder={searchLabel}
            spellCheck={false}
            autoComplete="off"
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={onKey}
            className="h-10 w-full rounded-md3-m border border-outline bg-transparent px-10 text-sm text-on-surface outline-none placeholder:text-on-surface-variant focus:border-2 focus:border-primary focus:px-[39px] [&::-webkit-search-cancel-button]:hidden"
          />
        </label>
        <div className="flex flex-col gap-4 sm:flex-row">
          <div
            id={`${id}-list`}
            role="listbox"
            aria-label={label}
            className="max-h-[40vh] min-h-24 shrink-0 overflow-y-auto overscroll-contain rounded-md3-l bg-surface-lowest py-1 sm:max-h-[55vh] sm:w-80"
          >
            {visible.length === 0 && (
              <p className="m-0 px-4 py-3 text-sm text-on-surface-variant">Nothing matches &ldquo;{query.trim()}&rdquo;.</p>
            )}
            {groups.map((g, gi) => {
              const options = g.items.map((it) => (
                <Option
                  key={it.value}
                  id={optionId(it)}
                  item={it}
                  active={it === active}
                  chosen={it.value === value}
                  onHighlight={() => setHighlight(it.value)}
                  onPick={() => pick(it)}
                />
              ))
              if (g.group === undefined) return <div key={`top-${gi}`}>{options}</div>
              const hid = `${id}-g${gi}`
              return (
                <div key={`${g.group}-${gi}`} role="group" aria-labelledby={hid}>
                  <div
                    id={hid}
                    className="px-4 pt-3 pb-1 text-xs font-medium tracking-wide text-on-surface-variant uppercase"
                  >
                    {g.group}
                  </div>
                  {options}
                </div>
              )
            })}
          </div>
          <div id={`${id}-details`} className="min-w-0 flex-1 rounded-md3-l border border-outline-variant p-4">
            {active === undefined ? (
              <p className="m-0 text-sm text-on-surface-variant">Nothing to show.</p>
            ) : (
              <div className="flex flex-col gap-3">
                <div>
                  <h3 className="m-0 text-base font-medium text-on-surface">{active.title}</h3>
                  {active.group !== undefined && <div className="text-xs text-on-surface-variant">{active.group}</div>}
                </div>
                {(active.line ?? '') !== '' && <p className="m-0 text-sm text-on-surface-variant">{active.line}</p>}
                {active.disabled === true && (active.reason ?? '') !== '' && (
                  <Note tone="warn">{active.reason}</Note>
                )}
                {details?.(active)}
              </div>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <span className="mr-auto text-xs text-on-surface-variant">
            {visible.length === items.length ? `${items.length} listed` : `${visible.length} of ${items.length}`}
          </span>
          <Button variant="outlined" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => pick(active)} disabled={active === undefined || active.disabled === true}>
            Select
          </Button>
        </div>
      </div>
    </Modal>
  )
}

function Option<T extends PickerItem>({
  id,
  item,
  active,
  chosen,
  onHighlight,
  onPick,
}: {
  id: string
  item: T
  active: boolean
  chosen: boolean
  onHighlight: () => void
  onPick: () => void
}) {
  const off = item.disabled === true
  return (
    <div
      id={id}
      role="option"
      aria-selected={active}
      aria-disabled={off || undefined}
      // The search box keeps focus: a click only moves the highlight.
      onMouseDown={(e) => e.preventDefault()}
      onClick={onHighlight}
      onDoubleClick={onPick}
      className={`flex cursor-pointer items-start gap-2 px-4 py-2 ${
        active ? 'bg-secondary-container text-on-secondary-container' : 'text-on-surface hover:bg-surface-high'
      } ${off ? 'opacity-60' : ''}`}
    >
      <span aria-hidden className="mt-0.5 grid size-4 shrink-0 place-items-center">
        {chosen && (
          <svg viewBox="0 0 24 24" className="size-4 fill-current">
            <path d="M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z" />
          </svg>
        )}
      </span>
      <span className="min-w-0 flex-1">
        <span className="block truncate text-sm">
          {item.title}
          {chosen && <span className="sr-only"> (current)</span>}
        </span>
        {off && (item.reason ?? '') !== '' ? (
          <span className="block truncate text-xs">{item.reason}</span>
        ) : (
          (item.line ?? '') !== '' && (
            <span className={`block truncate text-xs ${active ? 'opacity-80' : 'text-on-surface-variant'}`}>{item.line}</span>
          )
        )}
      </span>
    </div>
  )
}
