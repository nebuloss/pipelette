import { useState, type ReactNode } from 'react'
import type { LandingDraft } from '../domain/account'
import { KIND, type Catalog } from '../domain/catalog'
import { LandingMenu, type LandingNone } from '../domain/landing'
import { TerminalMenu, type TerminalNone } from '../domain/terminal-type'
import { useAction } from '../hooks'
import { Actions, Button, ChoiceCards, ErrorBanner, KeyValue, Modal, Muted, Note, Section, Stack } from '../primitives'
import { LandingFacts, LandingPicker, OffNote } from './landing'
import { OptionsForm } from './options'
import { TerminalPicker } from './terminal-type'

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
}

/**
 * Whether the place's protocol tells the server which terminal the client
 * is (telnet, SSH); if not (raw TCP, NS/VT), every session gets the type
 * set here. Its title, to say so.
 */
function reportsTerm(catalog: Catalog, place: EmulationPlace): { reports: boolean; title: string } {
  const p = catalog.extension(KIND.protocol, place.proto)
  return { reports: p?.reportsTerm ?? true, title: p?.title ?? place.proto }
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
  // Offered only while the type is the default one: never over a choice.
  const isDefault = place.forceable === true ? !draft.force : draft.term === ''
  const suggestion = fixed === undefined ? chosen?.suggestedTerm(catalog, effective, isDefault) : undefined
  const told = reportsTerm(catalog, place)
  return (
    <Stack gap={5}>
      <Section title="Emulation">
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
        <Stack gap={3}>
          <TerminalPicker
            catalog={catalog}
            value={draft.term}
            onChange={(t) => onChange(draft.withTerm(t))}
            none={place.termNone}
            disabled={disabled}
          />
          {place.forceable === true && !told.reports && (
            <Muted>{told.title} clients never say which terminal they are: every session gets this type.</Muted>
          )}
          {place.forceable === true && told.reports && (
            <ChoiceCards
              label="If the client says which terminal it is"
              value={draft.force ? 'force' : 'offer'}
              onChange={(v) => onChange(draft.withForce(v === 'force'))}
              disabled={disabled}
              options={[
                { id: 'offer', title: "Use the client's", description: 'This type is only for clients that do not say (PuTTY says xterm, for example).' },
                { id: 'force', title: 'Use this one anyway', description: 'Every session gets this type; what the client said still shows in Sessions.' },
              ]}
            />
          )}
          {termNote !== undefined && <Muted size="xs">{termNote}</Muted>}
          {suggestion !== undefined && chosen !== undefined && (
            <Note>
              <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
                <span>
                  {chosen.title} suits {chosen.terms.join(', ')}.
                </span>
                <Button variant="text" size="sm" onClick={() => onChange(draft.withTerm(suggestion))} disabled={disabled}>
                  Use {suggestion}
                </Button>
              </span>
            </Note>
          )}
        </Stack>
      </Section>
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
    <Modal title="Emulation settings" onClose={onClose} size="lg">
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
        {title} <span className="text-on-surface-variant">· terminal type {term.name}{term.when !== '' ? `, ${term.when}` : ''}</span>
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
      <span className={term.set ? 'font-mono' : ''}>{term.name}</span>
      {term.summary !== '' && <span className="text-on-surface-variant"> · {term.summary}</span>}
      {term.when !== '' && <span className="block text-xs text-on-surface-variant">{sentence(term.when)}.</span>}
    </span>,
  ])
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
 * The terminal type as a summary says it: its name, its summary, when it
 * applies; the '' one by what it means ("The server's (vt100)").
 */
function termLine(
  catalog: Catalog,
  place: EmulationPlace,
  draft: LandingDraft,
): { name: string; set: boolean; summary: string; when: string } {
  if (draft.term === '') return { name: place.termNone?.label ?? '', set: false, summary: '', when: '' }
  const when = !reportsTerm(catalog, place).reports
    ? 'for every session'
    : draft.force
      ? 'always, whatever the client says' : 'unless the client says it is another'
  const t = new TerminalMenu(catalog, draft.term, place.termNone).chosen
  return { name: draft.term, set: true, summary: t?.summary ?? '', when }
}

/** "each account's emulation" as a sentence: capitalised. */
function sentence(s: string): string {
  return s === '' ? s : s.charAt(0).toUpperCase() + s.slice(1)
}
