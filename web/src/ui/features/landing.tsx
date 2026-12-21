import type { ReactNode } from 'react'
import { KIND, OFF_HINT, type Catalog, type Extension } from '../domain/catalog'
import { LandingMenu, type Landing, type LandingFilter, type LandingItem, type LandingNone } from '../domain/landing'
import { settingsHref } from '../route'
import { CatalogPicker, Chip, InlineLink, KeyValue, Note } from '../primitives'
import { SpecChips } from './options'

/**
 * A session's application (the backend): the field shows the one chosen
 * (its title and summary) and "Change" opens the picker: the '' entry (`none`:
 * the account's own, the default) first, then the backends under their
 * group's heading, with a details pane (what it emulates, its logon, what
 * the server's protocol does natively for it, the terminal types it
 * suits). Under the field, the chosen one's facts.
 *
 * The one choice of an application: a server's (New server, its
 * Settings), and in EmulationSections (an account's application settings,
 * the new-account and new-session dialogs); LandingMenu decides what is
 * listed, `filter` what the terminal can run.
 */
export function LandingPicker({
  catalog,
  value,
  onChange,
  none,
  proto,
  filter,
  disabled,
}: {
  catalog: Catalog
  value: string
  onChange: (backend: string) => void
  /** What '' means here. */
  none: LandingNone
  /** The server's protocol: says whether it carries a record or form device natively. */
  proto?: string
  /** What the terminal can run; none: every application. */
  filter?: LandingFilter
  disabled?: boolean
}) {
  const menu = new LandingMenu(catalog, value, none, proto, filter)
  const chosen = menu.chosen
  const protocol = menu.protocol
  return (
    <div className="flex flex-col gap-2">
      <CatalogPicker
        label="Application"
        action="Change"
        title="Select application"
        searchLabel="Find an application"
        items={menu.items}
        value={value}
        onChange={onChange}
        details={(it) => <ApplicationDetails item={it} protocol={protocol} />}
        disabled={disabled}
      />
      {chosen !== undefined && <LandingFacts landing={chosen} protocol={protocol} />}
      {chosen?.ext.off === true && <OffNote landing={chosen} />}
    </div>
  )
}

/** What an application is, as chips: what it emulates, its logon, the native fact, what it suits. */
export function LandingFacts({ landing, protocol }: { landing: Landing; protocol?: Extension }) {
  const facts = landing.facts(protocol)
  if (facts.length === 0 && landing.suitsLine === '') return null
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {facts.map((f) => (
        <Chip key={f}>{f}</Chip>
      ))}
      {landing.suitsLine !== '' && <Chip>{landing.suitsLine}</Chip>}
    </div>
  )
}

/** An application turned off in Settings: sessions are refused until another is chosen. */
export function OffNote({ landing }: { landing: Landing }) {
  return (
    <Note tone="warn">
      {landing.title} is {OFF_HINT}: choose another, or turn it on again in{' '}
      <InlineLink href={settingsHref(KIND.backend)}>Settings</InlineLink>.
    </Note>
  )
}

/** The details pane of one application: what it emulates, its logon, its device, what it suits. */
function ApplicationDetails({ item, protocol }: { item: LandingItem; protocol?: Extension }) {
  const l = item.landing
  if (l === undefined) return null
  const native = l.nativeFact(protocol)
  const rows: [string, ReactNode][] = [
    ['Emulates', l.emulates !== '' ? l.emulates : 'Nothing: a test tool'],
    [
      'Logon',
      l.logon !== ''
        ? `Its own: ${l.logon}`
        : `The ${protocol !== undefined ? `${protocol.title} ` : ''}sign-in or the login prompt`,
    ],
  ]
  if (native !== '') rows.push(['Terminal', native])
  rows.push(['Suits', l.terms.length > 0 ? <span className="font-mono">{l.terms.join(', ')}</span> : 'Any terminal type'])
  rows.push(['Follows', <SpecChips ext={l.ext} />])
  return <KeyValue items={rows} />
}
