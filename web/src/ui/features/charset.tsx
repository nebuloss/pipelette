import type { ReactNode } from 'react'
import type { Catalog } from '../domain/catalog'
import { CharsetMenu, type CharsetItem, type CharsetNone } from '../domain/charset'
import { CatalogPicker, KeyValue } from '../primitives'
import { SpecChips } from './options'

/**
 * The character set the host sends: the field shows the one chosen (PuTTY's
 * name for it, and what it covers) and "Change" opens the picker, the sets
 * under their group's heading, with a details pane. CharsetMenu decides
 * what is listed.
 */
export function CharsetPicker({
  catalog,
  value,
  onChange,
  none,
  disabled,
}: {
  catalog: Catalog
  value: string
  onChange: (id: string) => void
  /** What '' means here; none: a set must be chosen (a server's). */
  none?: CharsetNone
  disabled?: boolean
}) {
  const menu = new CharsetMenu(catalog, value, none)
  return (
    <CatalogPicker
      label="Character set"
      action="Change"
      title="Select character set"
      searchLabel="Find a character set"
      items={menu.items}
      value={value}
      onChange={onChange}
      details={(it) => <CharsetDetails item={it} menu={menu} />}
      disabled={disabled}
    />
  )
}

/** The details pane of one set: what to set in PuTTY, its other names, where it is specified. */
function CharsetDetails({ item, menu }: { item: CharsetItem; menu: CharsetMenu }) {
  const e = item.set
  if (e === undefined) return null
  const cs = e.charset
  const rows: [string, ReactNode][] = [
    ['In PuTTY', <span>Remote character set: <span className="font-mono">{cs?.name ?? e.name}</span></span>],
    [
      'Names',
      <span className="font-mono">
        {e.name}
        {e.aliases.length > 0 && <span className="text-on-surface-variant">{`, ${e.aliases.join(', ')}`}</span>}
      </span>,
    ],
    ['Group', menu.groupTitle(e)],
    ['Bytes', cs?.utf8 === true ? 'UTF-8: one to four bytes a character, no translation' : 'One byte a character; what the set lacks is sent as ?'],
    ['Follows', <SpecChips ext={e} />],
  ]
  return <KeyValue items={rows} />
}
