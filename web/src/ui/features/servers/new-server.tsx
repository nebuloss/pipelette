import { useState, type FormEvent, type ReactNode } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND, type Catalog } from '../../domain/catalog'
import { ProtocolMenu, nativeLine, signInLine, type ProtocolItem } from '../../domain/protocol'
import { SERVER_DEFAULTS, ServerDraft } from '../../domain/server'
import { useAction } from '../../hooks'
import { navigate, serverHref } from '../../route'
import { Actions, Banner, Button, CatalogPicker, Field, KeyValue, Modal, Segmented, Stack, Switch } from '../../primitives'
import { SpecChips } from '../options'
import { ApplicationFields, BindingFields, Step, TerminalFields, hasSessionSteps } from './setup'

/**
 * Adding a server, in a dialog of four steps: its protocol (a picker under
 * the protocols' groups, with what each is; its transport when more than
 * one is on), its bindings (a port, the protocol's usual one until typed,
 * on an interface; several if it is to listen on more), its terminal (the client's type, a fixed one, IBM displays) and
 * its application (only what the terminal can run), these two only for a
 * protocol whose connections are terminal sessions; then an optional
 * name. Everything else starts at its defaults and is changed on the
 * server's Overview, where it opens once created.
 */
export function NewServer({ onClose }: { onClose: () => void }) {
  const catalog = useCatalog()
  const [draft, setDraft] = useState(() => ServerDraft.blank(catalog))
  const { pending, error, setError, run } = useAction()
  const p = draft.plain
  const menu = new ProtocolMenu(catalog, draft.proto)
  // Terminal and Application only where its connections are terminal
  // sessions (the protocol's metadata says): two steps for chargen.
  const sessions = hasSessionSteps(catalog, draft)
  // How connections are accepted: plain TCP, or TLS first (telnet over
  // TLS); any protocol runs on either.
  const transports = catalog.on(KIND.transport)
  const transport = catalog.extension(KIND.transport, draft.transport)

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
        <Stack gap={5}>
          <Step n={1} title="Protocol">
            <CatalogPicker
              label="Protocol"
              action={draft.proto === '' ? 'Choose' : 'Change'}
              title="Choose a protocol"
              searchLabel="Find a protocol"
              empty="None yet: what will clients speak?"
              items={menu.items}
              value={draft.proto}
              onChange={(name) => setDraft(draft.pickProtocol(name, catalog))}
              details={(it) => <ProtocolDetails item={it} catalog={catalog} />}
              disabled={pending}
            />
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
          </Step>
          <Step n={2} title="Bindings">
            <BindingFields catalog={catalog} draft={draft} onChange={setDraft} />
          </Step>
          {sessions && (
            <>
              <Step n={3} title="Terminal">
                <TerminalFields catalog={catalog} draft={draft} onChange={setDraft} disabled={pending} />
              </Step>
              <Step n={4} title="Application">
                <ApplicationFields catalog={catalog} draft={draft} onChange={setDraft} disabled={pending} />
              </Step>
            </>
          )}
          <div>
            <Field label="Name (optional)" value={p.name} onChange={(name) => setDraft(draft.with({ name }))} />
            <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
              {p.name.trim() === '' && draft.proto !== '' && draft.address.port !== ''
                ? `Empty: ${draft.defaultName}.`
                : 'How logs and this page call it. No spaces.'}
            </p>
          </div>
          <Switch checked={p.enabled} onChange={(enabled) => setDraft(draft.with({ enabled }))} label="Start it now" />
          <p className="m-0 px-1 text-xs text-on-surface-variant">
            Everything else starts at its defaults: change it on the server&rsquo;s Overview afterwards.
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
export function ProtocolDetails({ item, catalog }: { item: ProtocolItem; catalog: Catalog }) {
  const pr = item.protocol
  const rows: [string, ReactNode][] = []
  if (pr.usualPort !== '') rows.push(['Usual port', <span className="font-mono">{pr.usualPort}</span>])
  rows.push(['Sign-in', signInLine(pr)])
  if (pr.runsEmulation) {
    rows.push([
      'Application',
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
    rows.push(['Application', 'None: its connections are not terminal sessions'])
  }
  rows.push(['Follows', <SpecChips ext={pr} />])
  rows.push(['Maturity', pr.experimental ? 'Experimental' : 'Stable'])
  return <KeyValue items={rows} />
}

/** A summary as a sentence: capitalised. */
function sentence(s: string): string {
  return s === '' ? s : s.charAt(0).toUpperCase() + s.slice(1)
}
