import { useState, type ReactNode } from 'react'
import type { LandingDraft } from '../domain/account'
import { SERVER_DEFAULTS } from '../domain/server'
import { KIND, type Catalog } from '../domain/catalog'
import { LandingMenu, type LandingNone } from '../domain/landing'
import { TerminalMenu, type TerminalNone } from '../domain/terminal-type'
import { CharsetMenu, type CharsetNone } from '../domain/charset'
import { useAction } from '../hooks'
import { Actions, Button, ChoiceCards, ErrorBanner, KeyValue, Modal, Muted, Note, Section, Stack } from '../primitives'
import { LandingFacts, LandingPicker, OffNote } from './landing'
import { OptionsForm } from './options'
import { TerminalPicker, TerminalPickerDialog } from './terminal-type'
import { CharsetPicker } from './charset'

/**
 * Where an emulation is chosen, and what its defaults mean there: a
 * server's (its '' is each account's own; its terminal type is always set,
 * and may be forced), an account's ('' is the default backend; its '' type
 * the server's), a new session's.
 */
export interface EmulationPlace {
  /** The server's protocol: what it carries natively. */
  proto: string
  /** What the '' emulation means here. */
  none: LandingNone
  /**
   * What the '' terminal type means here, and the type it stands for;
   * none: a type is always set (a server's).
   */
  termNone?: TerminalNone & { value: string }
  /** A server's: its type is either the one used when the client sends none, or forced for every session. */
  forceable?: boolean
  /**
   * An account's: its type is chosen in two cards, the '' one (`none`, the
   * server's) or a specific type (`some`, with the picker).
   */
  termChoice?: { none: string; noneHint: string; some: string; someHint: string }
  /**
   * Where the character set the host sends is chosen (a server, an
   * account); none: it is not (a new session gets its account's). `none`:
   * what an account's '' means, the server's set.
   */
  charset?: { none?: CharsetNone }
}

/** What the character set section says, once. */
const CHARSET_HINT = "Character set the host sends: what PuTTY's Remote character set must be."

/**
 * Whether the place's protocol tells the server which terminal the client
 * is (telnet, SSH); if not (raw TCP, NS/VT), every session gets the type
 * set here. Its title, to say so.
 */
function reportsTerm(catalog: Catalog, place: EmulationPlace): { reports: boolean; title: string; start: string } {
  const p = catalog.extension(KIND.protocol, place.proto)
  return {
    reports: p?.reportsTerm ?? true,
    title: p?.title ?? place.proto,
    start: (p?.startTerm ?? '') || SERVER_DEFAULTS.term,
  }
}

/** How many changed settings a summary lists before "and N more". */
const SUMMARY_SETTINGS = 4

/**
 * The emulation, its settings and the terminal type, as three sections in
 * this order: in the emulation settings dialog of a server and of an
 * account, and in the new-account and new-session dialogs. `fixed`, when
 * the server sets the emulation for every session, replaces the first two.
 */
export function EmulationSections({
  catalog,
  place,
  draft,
  onChange,
  accounts,
  fixed,
  termNote,
  disabled,
}: {
  catalog: Catalog
  place: EmulationPlace
  draft: LandingDraft
  onChange: (d: LandingDraft) => void
  /** The account names, for a setting that names one. */
  accounts?: readonly string[]
  /** Said in place of the emulation and its settings when this place does not choose it. */
  fixed?: ReactNode
  /** Said under the terminal type. */
  termNote?: ReactNode
  disabled?: boolean
}) {
  const menu = new LandingMenu(catalog, draft.backend, place.none, place.proto)
  const chosen = menu.chosen
  const effective = draft.term === '' ? (place.termNone?.value ?? '') : draft.term
  const told = reportsTerm(catalog, place)
  // Offered only while the type is the default one: never over a choice.
  // A server's default is the client's type, or, when its clients never
  // say, the protocol's starting type; an account's, the server's.
  const isDefault =
    place.forceable === true ? (told.reports ? !draft.force : draft.term === told.start) : draft.term === ''
  const suggestion = fixed === undefined ? chosen?.suggestedTerm(catalog, effective, isDefault) : undefined
  return (
    <Stack gap={5}>
      <Section title="Application">
        {fixed !== undefined ? (
          <Muted>{fixed}</Muted>
        ) : (
          <LandingPicker
            catalog={catalog}
            value={draft.backend}
            onChange={(b) => onChange(draft.withBackend(b, catalog))}
            none={place.none}
            proto={place.proto}
            disabled={disabled}
          />
        )}
      </Section>
      {fixed === undefined && draft.backend !== '' && (
        <Section title="Settings">
          <OptionsForm
            model={draft.options}
            onChange={(m) => onChange(draft.withOptions(m))}
            accounts={accounts}
            empty="No settings."
          />
        </Section>
      )}
      <Section title="Terminal type">
        <TerminalTypeChoice
          catalog={catalog}
          place={place}
          draft={draft}
          onChange={onChange}
          termNote={termNote}
          disabled={disabled}
          suggestion={
            suggestion !== undefined && chosen !== undefined
              ? { text: `${chosen.title} suits ${chosen.terms.join(', ')}.`, term: suggestion }
              : undefined
          }
        />
      </Section>
      {place.charset !== undefined && (
        <Section title="Character set">
          <Stack gap={3}>
            <CharsetPicker
              catalog={catalog}
              value={draft.charset}
              onChange={(c) => onChange(draft.withCharset(c))}
              none={place.charset.none}
              disabled={disabled}
            />
            <Muted size="xs">
              {CHARSET_HINT} The applications write and read Unicode; the server translates at the connection, and sends
              what the set lacks as ?.
            </Muted>
          </Stack>
        </Section>
      )}
    </Stack>
  )
}

/**
 * The terminal type section, a choice first and the picker only where it
 * is needed:
 *
 * - a server whose clients say their type: "The client's" (the fallback
 *   for those that do not is one line with a "Change" link opening the
 *   picker) or "A fixed type" (the picker field); term_force is that choice;
 * - a server whose clients never say: the picker, every session gets it;
 * - an account (`termChoice`): "The server's" ('') or "A specific type";
 * - elsewhere (a new session): the picker, its '' entry first.
 *
 * The emulation's suggested type, applied on a server whose clients say
 * theirs, makes it the fixed type: what an emulation that needs that
 * terminal wants.
 */
function TerminalTypeChoice({
  catalog,
  place,
  draft,
  onChange,
  termNote,
  disabled,
  suggestion,
}: {
  catalog: Catalog
  place: EmulationPlace
  draft: LandingDraft
  onChange: (d: LandingDraft) => void
  termNote?: ReactNode
  disabled?: boolean
  suggestion?: { text: string; term: string }
}) {
  const [picking, setPicking] = useState(false)
  const told = reportsTerm(catalog, place)
  const server = place.forceable === true
  const account = place.termChoice
  const picker = (none?: TerminalNone) => (
    <TerminalPicker catalog={catalog} value={draft.term} onChange={(t) => onChange(draft.withTerm(t))} none={none} disabled={disabled} />
  )

  let body: ReactNode
  if (server && told.reports) {
    body = (
      <>
        <ChoiceCards
          label="Terminal type"
          value={draft.force ? 'fixed' : 'client'}
          onChange={(v) => onChange(draft.withForce(v === 'fixed'))}
          disabled={disabled}
          options={[
            { id: 'client', title: "The client's", description: 'Each session gets the type the client says it is.' },
            { id: 'fixed', title: 'A fixed type', description: 'Every session gets the type chosen here.' },
          ]}
        />
        {draft.force ? (
          <>
            {picker()}
            <Muted>What the client said still shows in Sessions.</Muted>
          </>
        ) : (
          <p className="m-0 flex flex-wrap items-center gap-x-2 text-sm text-on-surface-variant">
            <span>
              Clients that do not say get <span className="font-mono text-on-surface">{draft.term}</span>.
            </span>
            <Button variant="text" size="sm" onClick={() => setPicking(true)} disabled={disabled}>
              Change
            </Button>
          </p>
        )}
        {picking && (
          <TerminalPickerDialog
            catalog={catalog}
            value={draft.term}
            onChange={(t) => onChange(draft.withTerm(t))}
            onClose={() => setPicking(false)}
          />
        )}
      </>
    )
  } else if (server) {
    body = (
      <>
        {picker()}
        <Muted>{told.title} clients never say which terminal they are: every session gets this type.</Muted>
      </>
    )
  } else if (account !== undefined) {
    const specific = draft.term !== ''
    body = (
      <>
        <ChoiceCards
          label="Terminal type"
          value={specific ? 'some' : 'none'}
          onChange={(v) => {
            if (v === 'none') onChange(draft.withTerm(''))
            else if (!specific) onChange(draft.withTerm(place.termNone?.value || SERVER_DEFAULTS.term))
          }}
          disabled={disabled}
          options={[
            { id: 'none', title: account.none, description: account.noneHint },
            { id: 'some', title: account.some, description: account.someHint },
          ]}
        />
        {specific && picker()}
      </>
    )
  } else {
    body = picker(place.termNone)
  }

  // On a server whose clients say their type, the suggestion fixes it.
  const apply = (t: string) => onChange(server && told.reports ? draft.withTerm(t).withForce(true) : draft.withTerm(t))
  return (
    <Stack gap={3}>
      {body}
      {termNote !== undefined && <Muted size="xs">{termNote}</Muted>}
      {suggestion !== undefined && (
        <Note>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>{suggestion.text}</span>
            <Button variant="text" size="sm" onClick={() => apply(suggestion.term)} disabled={disabled}>
              Use {suggestion.term}
            </Button>
          </span>
        </Note>
      )}
    </Stack>
  )
}

/**
 * The emulation settings dialog, a server's or an account's: the sections
 * on a copy of what is stored, then Cancel and Save. Save sends it
 * (`onSave`) and closes; a failure stays in the dialog.
 */
export function EmulationModal({
  catalog,
  place,
  initial,
  onSave,
  onClose,
  accounts,
  termNote,
  saveNote,
}: {
  catalog: Catalog
  place: EmulationPlace
  /** What is stored now. */
  initial: LandingDraft
  onSave: (d: LandingDraft) => Promise<unknown>
  onClose: () => void
  accounts?: readonly string[]
  termNote?: ReactNode
  /** What saving does, beside the buttons: "Saving restarts the server." */
  saveNote?: ReactNode
}) {
  const [draft, setDraft] = useState(initial)
  const { pending, error, setError, run } = useAction()
  const save = async () => {
    const problems = draft.errors()
    if (problems.length > 0) return setError(problems.join(' '))
    if (await run('save', () => onSave(draft))) onClose()
  }
  return (
    <Modal title="Application settings" onClose={onClose} size="lg">
      <Stack gap={5}>
        <EmulationSections
          catalog={catalog}
          place={place}
          draft={draft}
          onChange={setDraft}
          accounts={accounts}
          termNote={termNote}
          disabled={pending}
        />
        <ErrorBanner error={error} />
        <Actions end>
          {saveNote !== undefined && <span className="mr-auto text-xs text-on-surface-variant">{saveNote}</span>}
          <Button variant="outlined" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button onClick={() => void save()} busy={pending} disabled={draft.sameAs(initial)}>
            Save
          </Button>
        </Actions>
      </Stack>
    </Modal>
  )
}

/**
 * What an emulation comes to, read only: its title and summary (or what
 * the '' choice means), its facts, the settings that differ from their
 * defaults, and the terminal type with when it applies.
 */
export function EmulationSummary({
  catalog,
  place,
  draft,
  compact = false,
}: {
  catalog: Catalog
  place: EmulationPlace
  draft: LandingDraft
  /** One line, for a row: the title and the terminal type. */
  compact?: boolean
}) {
  const menu = new LandingMenu(catalog, draft.backend, place.none, place.proto)
  const chosen = menu.chosen
  const title = draft.backend === '' ? place.none.label : (chosen?.title ?? draft.backend)
  const line = draft.backend === '' ? sentence(place.none.hint) : (chosen?.summary ?? 'Not built into this pipelette.')
  const term = termLine(catalog, place, draft)

  if (compact) {
    return (
      <p className="m-0 text-sm text-on-surface">
        {title} <span className="text-on-surface-variant">· terminal type: {lower(term.text)}</span>
      </p>
    )
  }

  const rows: [string, ReactNode][] = []
  if (draft.backend !== '' && !draft.options.empty) {
    const changes = draft.options.changes
    const shown = changes.slice(0, SUMMARY_SETTINGS)
    rows.push([
      'Settings',
      changes.length === 0
        ? 'Defaults'
        : `${shown.map(([l, v]) => `${l}: ${v}`).join(' · ')}${changes.length > shown.length ? ` and ${changes.length - shown.length} more` : ''}`,
    ])
  }
  rows.push([
    'Terminal type',
    <span>
      {term.text}
      {term.summary !== '' && <span className="block text-xs text-on-surface-variant">{term.summary}</span>}
    </span>,
  ])
  if (place.charset !== undefined) {
    const cs = charsetLine(catalog, place, draft)
    rows.push([
      'Character set',
      <span>
        {cs.text}
        {cs.summary !== '' && <span className="block text-xs text-on-surface-variant">{cs.summary}</span>}
      </span>,
    ])
  }
  return (
    <Stack gap={3}>
      <div>
        <div className="text-base text-on-surface">{title}</div>
        {line !== '' && <div className="text-sm text-on-surface-variant">{line}</div>}
      </div>
      {chosen !== undefined && <LandingFacts landing={chosen} protocol={menu.protocol} />}
      {chosen?.ext.off === true && <OffNote landing={chosen} />}
      <KeyValue items={rows} />
    </Stack>
  )
}

/**
 * The terminal type as a summary says it: "The client's (vt100 if it does
 * not say)", "vt100, fixed", "hp2392 (HP NS/VT clients never say)" for a
 * server; "The server's (vt100)" or the type for an account. `type` is the
 * type named, for its summary; '' when it is the client's.
 */
function termLine(catalog: Catalog, place: EmulationPlace, draft: LandingDraft): { text: string; type: string; summary: string } {
  const summaryOf = (t: string) => new TerminalMenu(catalog, t, place.termNone).chosen?.summary ?? ''
  if (draft.term === '') return { text: place.termNone?.label ?? '', type: '', summary: '' }
  if (place.forceable === true) {
    const told = reportsTerm(catalog, place)
    if (!told.reports) return { text: `${draft.term} (${told.title} clients never say)`, type: draft.term, summary: summaryOf(draft.term) }
    if (draft.force) return { text: `${draft.term}, fixed`, type: draft.term, summary: summaryOf(draft.term) }
    return { text: `The client's (${draft.term} if it does not say)`, type: '', summary: '' }
  }
  return { text: draft.term, type: draft.term, summary: summaryOf(draft.term) }
}

/** The character set as a summary says it: "ISO-8859-1", "The server's (UTF-8)"; what it covers under it. */
function charsetLine(catalog: Catalog, place: EmulationPlace, draft: LandingDraft): { text: string; summary: string } {
  if (draft.charset === '') return { text: place.charset?.none?.label ?? catalog.charsetName(''), summary: '' }
  const e = new CharsetMenu(catalog, draft.charset).chosen
  return { text: e?.charset?.name ?? draft.charset, summary: e?.charset?.title ?? 'Not built into this pipelette.' }
}

/** "The client's (...)" inside a line: its first letter lower case, a type name left as it is. */
function lower(s: string): string {
  return s.startsWith('The ') ? `the ${s.slice(4)}` : s
}

/** "each account's emulation" as a sentence: capitalised. */
function sentence(s: string): string {
  return s === '' ? s : s.charAt(0).toUpperCase() + s.slice(1)
}
