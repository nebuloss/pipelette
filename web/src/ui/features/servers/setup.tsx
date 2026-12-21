import { useState, type ReactNode } from 'react'
import { api } from '../../../api/client'
import type { NetInterface } from '../../../api/types'
import { useCatalog } from '../../catalog'
import { KIND, type Catalog } from '../../domain/catalog'
import { LandingMenu, blockTerminalFilter, type LandingNone } from '../../domain/landing'
import { Address } from '../../domain/address'
import { SERVER_DEFAULTS, ServerDraft, type AddrRow, type Server } from '../../domain/server'
import {
  CODE_PAGE_OPTION,
  CODE_PAGES,
  ServerTerminalMenu,
  type ServerTerminalItem,
} from '../../domain/server-terminal'
import { useLoader } from '../../hooks'
import { Button, Card, CatalogPicker, Chip, Field, KeyValue, Muted, Note, Overline, Select, Stack, tile, type SelectOption } from '../../primitives'
import { CharsetPicker } from '../charset'
import { LandingPicker, OffNote } from '../landing'
import { OptionsForm, SpecChips } from '../options'
import { TerminalDetails, TerminalPickerDialog } from '../terminal-type'
import { PortStatus, usePortCheck } from './port-check'

/**
 * A server is four choices, in this order: its protocol, its bindings
 * (the ports it listens on, each on an interface), its terminal (what its
 * clients are) and its application (what runs behind); the last two only
 * where its protocol's connections are terminal sessions (its metadata,
 * `runsEmulation`). The New server dialog asks them as steps; the
 * server's Overview shows them first,
 * each with a Change opening the same section in a dialog
 * (setup-dialog.tsx; the ids below are the dialogs' names in a link,
 * /servers/<uid>#bindings).
 */
export const SETUP_SECTION = {
  protocol: 'protocol',
  bindings: 'bindings',
  terminal: 'terminal',
  application: 'application',
} as const

/** One of the four choices, by its section id. */
export type SetupSection = (typeof SETUP_SECTION)[keyof typeof SETUP_SECTION]

/** What the application '' means on a server: each account's own, or the default where there are no accounts. */
export function serverNone(catalog: Catalog, proto: string): LandingNone {
  const fallback = catalog.emulationTitle('').toLowerCase()
  return catalog.accountType(proto) !== undefined
    ? { label: "The account's choice", hint: `each account's application (${fallback} unless it says otherwise)` }
    : { label: `Default (${fallback})`, hint: 'what a session that names nothing else gets' }
}

/** One step of the New server dialog: its number and title over what it asks. */
export function Step({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex flex-col gap-3">
      <h3 className="m-0 flex items-center gap-2 text-sm font-medium text-on-surface">
        <span
          aria-hidden
          className="grid size-6 shrink-0 place-items-center rounded-md3-full bg-secondary-container text-xs text-on-secondary-container"
        >
          {n}
        </span>
        {title}
      </h3>
      {children}
    </section>
  )
}

/** The protocol's sessions run nothing (FTP, echo, a proxy): what the Terminal and Application say. */
function NoSessions({ catalog, draft }: { catalog: Catalog; draft: ServerDraft }) {
  if (draft.proto === '') return <Muted>Chosen once the protocol is.</Muted>
  const p = draft.protocol(catalog)
  return <Muted>None: {p?.title ?? draft.proto} connections are not terminal sessions.</Muted>
}

/**
 * Whether the draft has a Terminal and an Application to choose: no
 * protocol yet (they wait for it), or one whose connections are terminal
 * sessions (one not built in is assumed to).
 */
export function hasSessionSteps(catalog: Catalog, draft: ServerDraft): boolean {
  return draft.proto === '' || runsSessions(catalog, draft)
}

/** Whether the draft's protocol runs terminal sessions (one not built in is assumed to). */
function runsSessions(catalog: Catalog, draft: ServerDraft): boolean {
  if (draft.proto === '') return false
  const p = draft.protocol(catalog)
  return p === undefined || p.runsEmulation
}

/** The server as saved, for the Bindings step: its own ports are not taken from its point of view. */
export type StoredAddrs = { uid: string; addrs: readonly string[] }

/**
 * The Bindings step: the server's bindings, one row each (the port, the
 * protocol's usual one until typed, and the interface), checked live as
 * they are typed (usePortCheck, a check per row). A server may have
 * several: "Add a binding" adds a row, each but the last can go. Rows of
 * one server that overlap are flagged here; the check of another server's
 * ports leaves the server's own out. `stored`: the server as saved.
 */
export function BindingFields({
  catalog,
  draft,
  onChange,
  stored,
}: {
  catalog: Catalog
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  stored?: StoredAddrs
}) {
  const interfaces = useLoader((signal) => api.status.interfaces(signal)).data ?? []
  const rows = draft.plain.addrs
  const overlaps = draft.overlaps
  const many = rows.length > 1
  return (
    <Stack gap={4}>
      {rows.map((_, i) => (
        <BindingRowFields
          key={i}
          index={i}
          many={many}
          catalog={catalog}
          draft={draft}
          onChange={onChange}
          stored={stored}
          interfaces={interfaces}
          overlaps={overlaps[i] ?? -1}
        />
      ))}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button variant="text" size="sm" icon="add" onClick={() => onChange(draft.addAddr())}>
          Add a binding
        </Button>
        <span className="text-xs text-on-surface-variant">
          {many
            ? 'It listens on all of them at once: the same server, accounts and connections.'
            : 'Another port, or another interface: 2323 everywhere and 23 on loopback, say.'}
        </span>
      </div>
    </Stack>
  )
}

/** One binding of the Bindings step: port, interface, what the check says, and Remove when there are several. */
function BindingRowFields({
  index: i,
  many,
  catalog,
  draft,
  onChange,
  stored,
  interfaces,
  overlaps,
}: {
  index: number
  many: boolean
  catalog: Catalog
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  stored?: StoredAddrs
  interfaces: NetInterface[]
  /** The earlier row it overlaps, or -1. */
  overlaps: number
}) {
  const row = draft.plain.addrs[i] ?? { host: '', port: '' }
  const addr = draft.addresses[i] ?? new Address('', '')
  const port = usePortCheck(addr, stored?.uid, draft.proto)
  const addrProblem = row.port === '' || stored === undefined ? '' : addr.problem()
  const chosen = draft.protocol(catalog)
  const set = (patch: Partial<AddrRow>) => onChange(draft.withAddr(i, patch))
  return (
    <Stack gap={3}>
      <div className="flex flex-wrap items-center gap-4">
        <div className="w-full sm:w-36">
          <Field label={many ? `Binding ${i + 1}: port` : 'Port'} type="number" value={row.port} onChange={(port) => set({ port })} />
        </div>
        <div className="min-w-0 flex-1 basis-48">
          <Select
            label="Interface"
            value={row.host}
            options={interfaceOptions(interfaces, row.host)}
            onChange={(host) => set({ host })}
          />
        </div>
        {many && (
          <Button variant="text" size="sm" tone="error" onClick={() => onChange(draft.removeAddr(i))}>
            Remove this binding
          </Button>
        )}
      </div>
      <p className="m-0 px-1 text-xs text-on-surface-variant">
        {chosen !== undefined && chosen.usualPort !== '' && row.port === chosen.usualPort
          ? `Port ${row.port}: ${chosen.title}'s usual test port here. `
          : ''}
        {addr.allInterfaces
          ? 'All interfaces: reachable from outside.'
          : isLoopback(interfaces, row.host)
            ? 'Loopback: reachable from this machine only.'
            : 'Only through this interface.'}
      </p>
      {addrProblem !== '' && <Note tone="error">{addrProblem}</Note>}
      {overlaps >= 0 && (
        <Note tone="error">
          Overlaps binding {overlaps + 1}: the same port on the same interface (or one of them on every interface). Choose
          another port or interface.
        </Note>
      )}
      {overlaps < 0 && (
        <PortStatus
          report={port}
          onUse={(n) => set({ port: n })}
          own={stored !== undefined && stored.addrs.includes(addr.toString())}
        />
      )}
      {addr.privileged && (port === null || port.error === '') && (
        <Note>
          Port {addr.port} is below 1024: pipelette opens it only with the right to (root, or CAP_NET_BIND_SERVICE).
          Without, {many ? 'the server runs on its other bindings and shows why this one did not open' : 'the server is saved and shows why it did not open'}.
        </Note>
      )}
    </Stack>
  )
}

/**
 * The Terminal step: one picker (the client's type, IBM 3270 or 5250
 * displays where the protocol serves them, or a fixed type, under its
 * family), then what the choice needs: the type for clients that do not
 * say (the client's), the EBCDIC code page (IBM displays). `withCharset`:
 * the host's character set too, for a character terminal (the Overview's
 * Terminal dialog).
 */
export function TerminalFields({
  catalog,
  draft,
  onChange,
  withCharset = false,
  disabled,
}: {
  catalog: Catalog
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  withCharset?: boolean
  disabled?: boolean
}) {
  const [picking, setPicking] = useState(false)
  if (!runsSessions(catalog, draft)) return <NoSessions catalog={catalog} draft={draft} />
  const menu = new ServerTerminalMenu(catalog, draft)
  const kind = menu.kind
  const codePage = kind === 'ibm' ? draft.protoOptions.field(CODE_PAGE_OPTION) : undefined
  const proto = draft.protocol(catalog)
  return (
    <Stack gap={3}>
      <CatalogPicker
        label="Terminal"
        action="Change"
        title="Choose the terminal"
        searchLabel="Find a terminal type"
        items={menu.items}
        value={menu.value}
        onChange={(v) => onChange(draft.withTerminal(v, catalog))}
        details={(it) => <TerminalChoiceDetails item={it} draft={draft} />}
        disabled={disabled}
      />
      {kind === 'client' && (
        <p className="m-0 flex flex-wrap items-center gap-x-2 text-sm text-on-surface-variant">
          <span>
            Clients that do not say get <span className="font-mono text-on-surface">{draft.plain.term}</span>.
          </span>
          <Button variant="text" size="sm" onClick={() => setPicking(true)} disabled={disabled}>
            Change
          </Button>
        </p>
      )}
      {kind === 'type' && (
        <Muted>
          {menu.reports
            ? 'Every session gets this type, whatever the client says; what it said still shows in Sessions.'
            : `${proto?.title ?? draft.proto} clients never say which terminal they are: every session gets this type.`}
        </Muted>
      )}
      {codePage !== undefined && (
        <div>
          <Select
            label={codePage.label}
            value={draft.codePage}
            options={(codePage.spec.choices ?? []).map((c) => ({ value: c, label: `CP${c}`, hint: CODE_PAGES[c] }))}
            onChange={(v) => onChange(draft.withCodePage(v))}
          />
          <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
            The host&rsquo;s EBCDIC code page: set the emulator to the same one, or accents show wrong.
          </p>
        </div>
      )}
      {kind === 'ibm' && (
        <Muted size="xs">
          Only IBM {draft.ibmFamily} terminal types are served: another terminal is told which to use and disconnected.
        </Muted>
      )}
      {withCharset && kind !== 'ibm' && (
        <Stack gap={2}>
          <CharsetPicker
            catalog={catalog}
            value={draft.plain.charset}
            onChange={(charset) => onChange(draft.with({ charset }))}
            disabled={disabled}
          />
          <Muted size="xs">
            Character set the host sends: what PuTTY&rsquo;s Remote character set must be. The applications write and
            read Unicode; the server translates at the connection, and sends what the set lacks as ?.
          </Muted>
        </Stack>
      )}
      {picking && (
        <TerminalPickerDialog
          catalog={catalog}
          value={draft.plain.term}
          onChange={(term) => onChange(draft.with({ term }))}
          onClose={() => setPicking(false)}
        />
      )}
    </Stack>
  )
}

/** The details pane of one Terminal choice. */
function TerminalChoiceDetails({ item, draft }: { item: ServerTerminalItem; draft: ServerDraft }) {
  if (item.kind === 'type') return <TerminalDetails item={item} />
  if (item.kind === 'client') {
    return (
      <KeyValue
        items={[
          ['Each session', 'The terminal type its client announces (telnet TERMINAL-TYPE, SSH pty-req)'],
          ['Otherwise', <span className="font-mono">{draft.plain.term}</span>],
        ]}
      />
    )
  }
  const ibm = item.ibm
  if (ibm === undefined) return null
  const rows: [string, ReactNode][] = [
    [
      'Models',
      <span className="flex flex-wrap gap-1">
        {ibm.models.map((m) => (
          <Chip key={m}>{m}</Chip>
        ))}
      </span>,
    ],
    ['Application', 'The forms application (sign-on, menu, test panels) or another form application'],
    ['Code page', 'EBCDIC, chosen next'],
    ['Follows', <SpecChips ext={ibm.mode} />],
  ]
  return <KeyValue items={rows} />
}

/**
 * The Application step: the application picker, offering only what the
 * Terminal can run (IBM displays: the form applications), with "the
 * account's choice" where the protocol has accounts; the application's
 * own settings too with `withSettings` (the Overview's Application
 * dialog), and the terminal type
 * it suits offered while the Terminal is the client's.
 */
export function ApplicationFields({
  catalog,
  draft,
  onChange,
  accounts,
  withSettings = false,
  disabled,
}: {
  catalog: Catalog
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  accounts?: readonly string[]
  withSettings?: boolean
  disabled?: boolean
}) {
  if (!runsSessions(catalog, draft)) return <NoSessions catalog={catalog} draft={draft} />
  const filter = draft.blockTerminal ? blockTerminalFilter(draft.ibmFamily) : undefined
  const none = serverNone(catalog, draft.proto)
  const chosen = new LandingMenu(catalog, draft.backend, none, draft.proto).chosen
  const terminal = new ServerTerminalMenu(catalog, draft)
  const start = (draft.protocol(catalog)?.startTerm ?? '') || SERVER_DEFAULTS.term
  // Offered only over the default: the client's type, or the protocol's
  // starting one where clients never say.
  const isDefault = terminal.kind === 'client' || (!terminal.reports && draft.plain.term === start)
  const suggestion = filter === undefined ? chosen?.suggestedTerm(catalog, draft.plain.term, isDefault) : undefined
  return (
    <Stack gap={3}>
      <LandingPicker
        catalog={catalog}
        value={draft.backend}
        onChange={(b) => onChange(draft.withBackend(b, catalog))}
        none={none}
        proto={draft.proto}
        filter={filter}
        disabled={disabled}
      />
      {filter !== undefined && !draft.applicationFits(draft.backend, catalog) && (
        <Note tone="warn">
          {catalog.landingTitle(draft.backend)} does not run on IBM displays: their sessions get the forms application
          instead. Choose a form application.
        </Note>
      )}
      {filter !== undefined && (
        <Muted size="xs">
          IBM {draft.ibmFamily} displays run a form application. An account that names another gets the forms
          application.
        </Muted>
      )}
      {suggestion !== undefined && chosen !== undefined && (
        <Note>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>
              {chosen.title} suits {chosen.terms.join(', ')}.
            </span>
            <Button variant="text" size="sm" onClick={() => onChange(draft.withTerminal(suggestion, catalog))} disabled={disabled}>
              Use {suggestion} as the terminal
            </Button>
          </span>
        </Note>
      )}
      {withSettings && draft.backend !== '' && (
        <OptionsForm
          model={draft.backendOptions}
          onChange={(m) => onChange(draft.withBackendOptions(m))}
          accounts={accounts}
          empty="No settings."
        />
      )}
    </Stack>
  )
}

/**
 * The Overview's first card: the choices its protocol has, read only, each
 * with a button opening it in a dialog (`onEdit`, SetupDialog): the
 * protocol (Change protocol; Settings where it has any) and the bindings
 * always; the terminal and the application only where its connections
 * are terminal sessions (the protocol's metadata says: chargen, FTP or a
 * proxy has neither, so two tiles).
 */
export function ServerSetupCard({
  server,
  onEdit,
}: {
  server: Server
  onEdit: (section: SetupSection | typeof CHANGE_PROTOCOL) => void
}) {
  const catalog = useCatalog()
  const v = server.view
  const draft = ServerDraft.of(v, catalog)
  const proto = catalog.extension(KIND.protocol, v.proto)
  const runs = proto === undefined || proto.runsEmulation
  const hasSettings = proto === undefined || (proto.info.options ?? []).length > 0
  const e = server.endpoint
  const eps = server.endpoints
  const go = (section: SetupSection | typeof CHANGE_PROTOCOL) => () => onEdit(section)

  const terminal = runs ? new ServerTerminalMenu(catalog, draft) : undefined
  const term = terminal?.summary
  const none = serverNone(catalog, v.proto)
  const landing = new LandingMenu(catalog, draft.backend, none, v.proto).chosen
  // The first binding as the title; the line says the rest: whether it is
  // bound, the others, one not open.
  const first = eps[0]
  const bindingsLine =
    eps.length === 1
      ? `${e.live ? 'bound' : 'configured'}${first !== undefined && first.error !== '' ? ', not open' : ''}`
      : eps
          .slice(1)
          .map((ep) => `${ep.address.label}${ep.error !== '' ? ', not open' : ''}`)
          .join(' · ')

  return (
    <Card title="Setup">
      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <SetupTile
          label="Protocol"
          title={proto?.title ?? v.proto}
          line={`${e.transport}${proto !== undefined ? ` · ${proto.summary}` : ''}`}
          actions={[
            ...(hasSettings ? [{ label: 'Settings', onClick: go(SETUP_SECTION.protocol) }] : []),
            { label: 'Change protocol', onClick: go(CHANGE_PROTOCOL) },
          ]}
        />
        <SetupTile
          label={eps.length > 1 ? `Bindings (${eps.length})` : 'Binding'}
          title={<span className="font-mono">{first?.address.label ?? ''}</span>}
          line={bindingsLine}
          actions={[{ label: 'Change', onClick: go(SETUP_SECTION.bindings) }]}
        />
        {term !== undefined && (
          <SetupTile
            label="Terminal"
            title={term.title}
            line={
              terminal?.kind === 'ibm'
                ? term.line
                : `${term.line} · character set ${catalog.charsetName(draft.plain.charset)}`
            }
            actions={[{ label: 'Change', onClick: go(SETUP_SECTION.terminal) }]}
          />
        )}
        {runs && (
          <SetupTile
            label="Application"
            title={draft.backend === '' ? none.label : (landing?.title ?? draft.backend)}
            line={draft.backend === '' ? sentence(none.hint) : (landing?.summary ?? 'Not built into this pipelette')}
            actions={[{ label: 'Change', onClick: go(SETUP_SECTION.application) }]}
            note={landing?.ext.off === true ? <OffNote landing={landing} /> : undefined}
          />
        )}
      </div>
    </Card>
  )
}

/** The Overview's dialog that gives a server another protocol (change-protocol.tsx), by its name in a link. */
export const CHANGE_PROTOCOL = 'change-protocol'

/** One of the choices on the Overview, with the buttons that change it. */
function SetupTile({
  label,
  title,
  line,
  actions = [],
  note,
}: {
  label: string
  title: ReactNode
  line: string
  actions?: { label: string; onClick: () => void }[]
  note?: ReactNode
}) {
  return (
    <div className={`${tile} flex flex-col gap-1 px-4 py-3`}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Overline>{label}</Overline>
        {actions.length > 0 && (
          <span className="flex flex-wrap gap-1">
            {actions.map((a) => (
              <Button key={a.label} variant="text" size="sm" onClick={a.onClick}>
                {a.label}
              </Button>
            ))}
          </span>
        )}
      </div>
      <div className="text-base text-on-surface">{title}</div>
      {line !== '' && <div className="text-xs text-on-surface-variant">{line}</div>}
      {note}
    </div>
  )
}

/** "each account's application" as a sentence: capitalised. */
function sentence(s: string): string {
  return s === '' ? s : s.charAt(0).toUpperCase() + s.slice(1)
}

/**
 * The interface choice: all interfaces (the default, reachable from
 * outside), or one interface by name, listened on at its address (its IPv4
 * one when it has one). An address set before, or by hand, that no
 * interface has any more stays listed, so it is not lost.
 */
export function interfaceOptions(ifs: NetInterface[], host: string): SelectOption[] {
  const opts: SelectOption[] = [{ value: '', label: 'All interfaces', hint: 'reachable from outside' }]
  const wildcard = host === '0.0.0.0' || host === '::'
  if (wildcard) opts.push({ value: host, label: 'All interfaces', hint: 'as set before' })
  for (const i of ifs) {
    const at = i.addrs[0]
    if (at === undefined) continue
    opts.push({ value: at, label: i.name, hint: i.loopback ? 'this machine only' : i.up ? at : `${at}, down` })
  }
  if (host !== '' && !wildcard && !opts.some((o) => o.value === host)) {
    const owner = ifs.find((i) => i.addrs.includes(host))
    opts.push({ value: host, label: owner !== undefined ? owner.name : host, hint: owner !== undefined ? host : 'on no interface now' })
  }
  return opts
}
export function isLoopback(ifs: NetInterface[], host: string): boolean {
  return ifs.some((i) => i.loopback && i.addrs.includes(host)) || host === 'localhost'
}
