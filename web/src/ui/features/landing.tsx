import type { ReactNode } from 'react'
import { KIND, OFF_HINT, typeLabel, type Catalog, type Extension } from '../domain/catalog'
import { LandingMenu, type LandingItem, type LandingNone } from '../domain/landing'
import { settingsHref } from '../route'
import { Button, CatalogPicker, Chip, InlineLink, KeyValue, Note } from '../primitives'
import { SpecChips } from './options'

/**
 * A session's emulation: the field shows the one chosen (its title and
 * summary) and "Select emulation" opens the picker: the '' entry (the
 * account's own, the default) first, then the backends under their group's
 * heading, with a details pane (what it emulates, its logon, what the
 * server's protocol does natively for it, the terminal types it suits).
 * Under the field, the chosen one's facts, and, when it suits some
 * terminal types and the type set is the default, a button to use the
 * first one.
 *
 * The one choice of an emulation, on a server's Session card, on an
 * account and in the new-account and new-session dialogs; LandingMenu
 * decides what is listed.
 */
export function LandingPicker({
  catalog,
  value,
  onChange,
  none,
  proto,
  term,
  disabled,
}: {
  catalog: Catalog
  value: string
  onChange: (backend: string) => void
  /** What '' means here. */
  none: LandingNone
  /** The server's protocol: says whether it carries a record or form device natively. */
  proto?: string
  /**
   * The terminal type where this emulation applies (value: the one in
   * force, the default's when isDefault): when it is the default, the
   * chosen emulation's own is offered, set by `use`; never changed
   * without a click.
   */
  term?: {
    value: string
    isDefault: boolean
    use: (t: string) => void
    /** What a session gets now, said: "the server's (xterm)". */
    now: string
  }
  disabled?: boolean
}) {
  const menu = new LandingMenu(catalog, value, none, proto)
  const chosen = menu.chosen
  const protocol = menu.protocol
  const facts = chosen?.facts(protocol) ?? []
  const suggestion = term === undefined ? undefined : chosen?.suggestedTerm(catalog, term.value, term.isDefault)
  return (
    <div className="flex flex-col gap-2">
      <CatalogPicker
        label="Emulation"
        action="Select emulation"
        searchLabel="Find an emulation"
        items={menu.items}
        value={value}
        onChange={onChange}
        details={(it) => <EmulationDetails item={it} protocol={protocol} />}
        disabled={disabled}
      />
      {chosen !== undefined && (facts.length > 0 || chosen.suitsLine !== '') && (
        <div className="flex flex-wrap items-center gap-1.5 px-4">
          {facts.map((f) => (
            <Chip key={f}>{f}</Chip>
          ))}
          {chosen.suitsLine !== '' && <Chip>{chosen.suitsLine}</Chip>}
        </div>
      )}
      {suggestion !== undefined && term !== undefined && (
        <Note>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>
              {chosen?.title} suits {chosen?.terms.join(', ')}; sessions get {term.now}.
            </span>
            <Button variant="text" size="sm" onClick={() => term.use(suggestion)} disabled={disabled}>
              Use {suggestion}
            </Button>
          </span>
        </Note>
      )}
      {chosen?.ext.off === true && (
        <Note tone="warn">
          {chosen.title} is {OFF_HINT}: choose another, or turn it on again in{' '}
          <InlineLink href={settingsHref(KIND.backend)}>Settings</InlineLink>.
        </Note>
      )}
    </div>
  )
}

/** The details pane of one emulation: what it emulates, its logon, its device, what it suits. */
function EmulationDetails({ item, protocol }: { item: LandingItem; protocol?: Extension }) {
  const l = item.landing
  if (l === undefined) return null
  const native = l.nativeFact(protocol)
  const rows: [string, ReactNode][] = [
    ['Emulates', l.emulates !== '' ? l.emulates : 'Nothing: a test tool'],
    [
      'Logon',
      l.logon !== ''
        ? `Its own: ${l.logon}`
        : `The ${protocol !== undefined ? `${typeLabel(protocol.name)} ` : ''}sign-in or the login prompt`,
    ],
  ]
  if (native !== '') rows.push(['Terminal', native])
  rows.push(['Suits', l.terms.length > 0 ? <span className="font-mono">{l.terms.join(', ')}</span> : 'Any terminal type'])
  rows.push(['Follows', <SpecChips ext={l.ext} />])
  return <KeyValue items={rows} />
}
