import { useState, type FormEvent, type ReactNode } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND, type Catalog } from '../../domain/catalog'
import { ProtocolMenu, nativeLine, signInLine, type ProtocolItem } from '../../domain/protocol'
import { CODE_PAGE_OPTION, SERVER_DEFAULTS, ServerDraft } from '../../domain/server'
import { useAction, useLoader } from '../../hooks'
import { navigate, serverHref } from '../../route'
import {
  Actions,
  Banner,
  Button,
  CatalogPicker,
  Field,
  KeyValue,
  Modal,
  Note,
  Segmented,
  Select,
  Stack,
  Switch,
} from '../../primitives'
import { SpecChips } from '../options'
import { interfaceOptions, isLoopback } from './editor'
import { PortStatus, usePortCheck } from './port-check'

/**
 * Adding a server, in a dialog: only what it cannot do without — its
 * protocol, chosen in a picker under the protocols' groups with what each
 * is; its transport when more than one is on; its port (the protocol's
 * usual one until typed) and where it listens (all interfaces unless
 * chosen); an optional name. Everything else starts at its defaults and is
 * changed on the server's pages, where it opens once created.
 */
export function NewServer({ onClose }: { onClose: () => void }) {
  const catalog = useCatalog()
  const [draft, setDraft] = useState(() => ServerDraft.blank(catalog))
  const interfaces = useLoader((signal) => api.status.interfaces(signal)).data ?? []
  const { pending, error, setError, run } = useAction()
  const p = draft.plain
  const menu = new ProtocolMenu(catalog, draft.protocolChoice)
  // An IBM host: its code page is chosen here, as the terminals must match it.
  const codePage = draft.ibmHost !== '' ? draft.protoOptions.field(CODE_PAGE_OPTION) : undefined
  const chosen = draft.protocol(catalog)
  // How connections are accepted: plain TCP, or TLS first (telnet over
  // TLS). Chosen here only: a server keeps it.
  const transports = catalog.on(KIND.transport)
  const transport = catalog.extension(KIND.transport, draft.transport)
  const addr = draft.address
  const port = usePortCheck(addr, undefined, draft.proto)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) return setError(problems.join(' '))
    await run('create', async () => {
      const made = await api.servers.create(draft.toWire())
      onClose()
      navigate(serverHref(made.uid))
    })
  }

  return (
    <Modal title="New server" onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <CatalogPicker
            label="Protocol"
            action={draft.proto === '' ? 'Choose' : 'Change'}
            title="Choose a protocol"
            searchLabel="Find a protocol"
            empty="None yet: what will clients speak?"
            items={menu.items}
            value={draft.protocolChoice}
            onChange={(name) => setDraft(draft.pickProtocol(name, catalog))}
            details={(it) => <ProtocolDetails item={it} catalog={catalog} />}
            disabled={pending}
          />
          {codePage !== undefined && (
            <div>
              <Select
                label={codePage.label}
                value={String(draft.protoOptions.get(CODE_PAGE_OPTION))}
                options={(codePage.spec.choices ?? []).map((c) => ({ value: c, label: `CP${c}`, hint: CODE_PAGES[c] }))}
                onChange={(v) => setDraft(draft.withProtoOptions(draft.protoOptions.set(CODE_PAGE_OPTION, v)))}
              />
              <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
                The host&rsquo;s EBCDIC code page: set the emulator to the same one, or accents show wrong.
              </p>
            </div>
          )}
          {transports.length > 1 && (
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 px-1">
              <span className="text-xs text-on-surface-variant">Transport</span>
              <Segmented
                label="Transport"
                value={draft.transport}
                onChange={(name) => setDraft(draft.withTransport(name, catalog))}
                options={transports.map((t) => ({ id: t.name, label: t.summary, content: t.name.toUpperCase() }))}
              />
              {transport !== undefined && (
                <span className="min-w-0 basis-full text-xs text-on-surface-variant sm:basis-0 sm:flex-1">
                  {sentence(transport.summary)}.
                </span>
              )}
            </div>
          )}
          <div className="flex flex-wrap gap-4">
            <div className="w-full sm:w-36">
              <Field label="Port" type="number" value={p.port} onChange={(port) => setDraft(draft.with({ port }))} />
            </div>
            <div className="min-w-0 flex-1 basis-48">
              <Select
                label="Interface"
                value={p.host}
                options={interfaceOptions(interfaces, p.host)}
                onChange={(host) => setDraft(draft.with({ host }))}
              />
            </div>
          </div>
          <p className="m-0 -mt-2 px-1 text-xs text-on-surface-variant">
            {chosen !== undefined && chosen.usualPort !== '' && p.port === chosen.usualPort
              ? `Port ${p.port}: ${chosen.title}'s usual test port here. `
              : ''}
            {addr.allInterfaces
              ? 'All interfaces: reachable from outside.'
              : isLoopback(interfaces, p.host)
                ? 'Loopback: reachable from this machine only.'
                : 'Only through this interface.'}
          </p>
          <PortStatus report={port} onUse={(p) => setDraft(draft.with({ port: p }))} />
          {addr.privileged && (port === null || port.error === '') && (
            <Note>
              Port {addr.port} is below 1024: pipelette opens it only with the right to (root, or CAP_NET_BIND_SERVICE).
              Without, the server is saved and shows why it did not open.
            </Note>
          )}
          <div>
            <Field label="Name (optional)" value={p.name} onChange={(name) => setDraft(draft.with({ name }))} />
            <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
              {p.name.trim() === '' && draft.proto !== '' && p.port !== ''
                ? `Empty: ${draft.defaultName}.`
                : 'How logs and this page call it. No spaces.'}
            </p>
          </div>
          <Switch checked={p.enabled} onChange={(enabled) => setDraft(draft.with({ enabled }))} label="Start it now" />
          <p className="m-0 px-1 text-xs text-on-surface-variant">
            Everything else starts at its defaults: change it on the server&rsquo;s pages afterwards.
          </p>
          {error !== '' && <Banner tone="error">{error}</Banner>}
          <Actions end>
            <Button variant="outlined" onClick={onClose} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" busy={pending}>
              {pending ? 'Creating…' : 'Create server'}
            </Button>
          </Actions>
        </Stack>
      </form>
    </Modal>
  )
}

/**
 * The details pane of one protocol: its usual port, how accounts sign in,
 * what its sessions are, what it carries natively, the terminal type a
 * server starts with, what it follows and how mature it is.
 */
function ProtocolDetails({ item, catalog }: { item: ProtocolItem; catalog: Catalog }) {
  const pr = item.protocol
  const rows: [string, ReactNode][] = []
  if (pr.usualPort !== '') rows.push(['Usual port', <span className="font-mono">{pr.usualPort}</span>])
  rows.push(['Sign-in', signInLine(pr)])
  if (pr.runsEmulation) {
    rows.push([
      'Emulation',
      `Its sessions run one; ${pr.reportsTerm ? 'the client says which terminal it is' : 'the client never says which terminal it is'}`,
    ])
    const native = nativeLine(pr)
    if (native !== '') rows.push(['Native', native])
    const term = pr.startTerm !== '' ? pr.startTerm : SERVER_DEFAULTS.term
    const known = catalog.extension(KIND.terminal, term)
    rows.push([
      'Terminal type',
      <span>
        <span className="font-mono">{term}</span>
        {known !== undefined && <span className="text-on-surface-variant"> · {known.summary}</span>}
      </span>,
    ])
  } else {
    rows.push(['Emulation', 'None: its connections are not terminal sessions'])
  }
  rows.push(['Follows', <SpecChips ext={pr} />])
  rows.push(['Maturity', pr.experimental ? 'Experimental' : 'Stable'])
  return <KeyValue items={rows} />
}

/** A summary as a sentence: capitalised. */
function sentence(s: string): string {
  return s === '' ? s : s.charAt(0).toUpperCase() + s.slice(1)
}

/** What each EBCDIC code page is for, as the code page choice says it. */
const CODE_PAGES: Record<string, string> = {
  '037': 'US, Canada',
  '273': 'Germany, Austria',
  '277': 'Denmark, Norway',
  '278': 'Finland, Sweden',
  '280': 'Italy',
  '284': 'Spain, Latin America',
  '285': 'United Kingdom',
  '297': 'France',
  '500': 'International',
  '871': 'Iceland',
  '1047': 'Open systems (Latin-1)',
  '1140': 'US, Canada, with the euro',
  '1141': 'Germany, Austria, with the euro',
  '1142': 'Denmark, Norway, with the euro',
  '1143': 'Finland, Sweden, with the euro',
  '1144': 'Italy, with the euro',
  '1145': 'Spain, with the euro',
  '1146': 'United Kingdom, with the euro',
  '1147': 'France, with the euro',
  '1148': 'International, with the euro',
  '1149': 'Iceland, with the euro',
}
