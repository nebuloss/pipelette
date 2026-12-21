import type { ReactNode } from 'react'
import type { Catalog } from '../domain/catalog'
import { TerminalMenu, type TerminalItem, type TerminalNone } from '../domain/terminal-type'
import { CatalogPicker, CatalogPickerDialog, Chip, KeyValue } from '../primitives'
import { SpecChips } from './options'

/**
 * A terminal type: the field shows the one chosen (its name and summary)
 * and "Change" opens the picker ("Select terminal type"): the '' entry
 * (`none`: the server's, the terminal's own) first, when there is one, then the types under their
 * family's heading, with a details pane (names and aliases, family, what
 * it draws, specifications and maturity). TerminalMenu decides what is
 * listed.
 */
export function TerminalPicker({
  catalog,
  value,
  onChange,
  none,
  disabled,
}: {
  catalog: Catalog
  value: string
  onChange: (term: string) => void
  /** What '' means here; none: a type must be chosen (a server's). */
  none?: TerminalNone
  disabled?: boolean
}) {
  const menu = new TerminalMenu(catalog, value, none)
  return (
    <CatalogPicker
      label="Terminal type"
      action="Change"
      title="Select terminal type"
      searchLabel="Find a terminal type"
      items={menu.items}
      value={value}
      onChange={onChange}
      details={(it) => <TerminalDetails item={it} />}
      disabled={disabled}
    />
  )
}

/**
 * The terminal type picker's dialog alone, opened from a link ("Change")
 * where the type is not a field on the form: a server's fallback type
 * while clients say their own.
 */
export function TerminalPickerDialog({
  catalog,
  value,
  onChange,
  onClose,
}: {
  catalog: Catalog
  value: string
  onChange: (term: string) => void
  onClose: () => void
}) {
  const menu = new TerminalMenu(catalog, value)
  return (
    <CatalogPickerDialog
      title="Select terminal type"
      label="Terminal type"
      searchLabel="Find a terminal type"
      items={menu.items}
      value={value}
      details={(it) => <TerminalDetails item={it} />}
      onClose={onClose}
      onPick={(t) => {
        onClose()
        if (t !== value) onChange(t)
      }}
    />
  )
}

/** The details pane of one terminal type. */
export function TerminalDetails({ item }: { item: Pick<TerminalItem, 'terminal'> }) {
  const t = item.terminal
  if (t === undefined) return null
  const rows: [string, ReactNode][] = [
    [
      'TERM',
      <span className="font-mono">
        {t.name}
        {t.aliases.length > 0 && <span className="text-on-surface-variant">{`, ${t.aliases.join(', ')}`}</span>}
      </span>,
    ],
    ['Family', t.familyTitle],
    [
      'Draws',
      <span className="flex flex-wrap gap-1">
        {t.features.map((f) => (
          <Chip key={f}>{f}</Chip>
        ))}
      </span>,
    ],
    ['Follows', <SpecChips ext={t.ext} />],
    ['Maturity', t.ext.experimental ? 'Experimental' : 'Stable'],
  ]
  return <KeyValue items={rows} />
}
