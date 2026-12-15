import { useState, type FormEvent } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import { SERVER_DEFAULTS, ServerDraft } from '../../domain/server'
import { useAction, useLoader } from '../../hooks'
import { navigate, serverHref } from '../../route'
import { Actions, Banner, Button, Field, Modal, Select, Stack, Switch, type SelectOption } from '../../primitives'
import { interfaceOptions, isLoopback } from './editor'

/** The port a protocol is usually tried on here, offered when none is typed. */
const USUAL_PORT: Record<string, string> = {
  ssh: '2222',
  telnet: '2323',
  raw: '9000',
  echo: '7007',
  discard: '9009',
  chargen: '1919',
  daytime: '1313',
  time: '3737',
  socks: '1080',
  ftp: '2121',
  hpvt: '1570',
  httpconnect: '3128',
}

/**
 * The terminal type a protocol's servers start with, when the protocol
 * does not carry one: NS/VT never says what the terminal is.
 */
const USUAL_TERM: Record<string, string> = {
  hpvt: 'hp2392',
}

/**
 * Adding a server, in a dialog: only what it cannot do without — its type,
 * its port, and where it listens (all interfaces unless chosen) — and an
 * optional name. Everything else starts at its defaults and is changed on
 * the server's Settings page, where it opens once created.
 */
export function NewServer({ onClose }: { onClose: () => void }) {
  const catalog = useCatalog()
  const [draft, setDraft] = useState(() => {
    const d = ServerDraft.blank(catalog)
    return d.with({ port: USUAL_PORT[d.proto] ?? '' })
  })
  const interfaces = useLoader((signal) => api.status.interfaces(signal)).data ?? []
  const { pending, error, setError, run } = useAction()
  const p = draft.plain

  const protocols: SelectOption[] = catalog.on(KIND.protocol).map((e) => ({ value: e.name, label: e.name, hint: e.specLine }))
  // How connections are accepted: plain TCP, or TLS first (telnet over
  // TLS). Chosen here only: a server keeps it.
  const transports: SelectOption[] = catalog.on(KIND.transport).map((e) => ({ value: e.name, label: e.name.toUpperCase(), hint: e.info.summary }))
  const pickProto = (name: string) => {
    let d = draft.withProto(name, catalog)
    // A port still at the last protocol's usual one follows the new one.
    if (p.port === '' || p.port === USUAL_PORT[draft.proto]) d = d.with({ port: USUAL_PORT[name] ?? '' })
    // Likewise the terminal type, while it is still the last one's.
    const usualTerm = (proto: string) => USUAL_TERM[proto] ?? SERVER_DEFAULTS.term
    if (p.term === usualTerm(draft.proto)) d = d.with({ term: usualTerm(name) })
    setDraft(d)
  }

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
    <Modal title="New server" onClose={onClose}>
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <Select label="Protocol" value={draft.proto} options={protocols} onChange={pickProto} />
          {transports.length > 1 && (
            <Select
              label="Transport"
              value={draft.transport}
              options={transports}
              onChange={(name) => setDraft(draft.withTransport(name, catalog))}
            />
          )}
          <div className="flex flex-wrap gap-4">
            <div className="w-full sm:w-36">
              <Field label="Port" type="number" value={p.port} onChange={(port) => setDraft(draft.with({ port }))} autoFocus />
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
            {draft.address.allInterfaces
              ? 'All interfaces: reachable from outside.'
              : isLoopback(interfaces, p.host)
                ? 'Loopback: reachable from this machine only.'
                : 'Only through this interface.'}
          </p>
          <div>
            <Field label="Name (optional)" value={p.name} onChange={(name) => setDraft(draft.with({ name }))} />
            <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
              {p.name.trim() === '' && p.port !== '' ? `Empty: ${draft.defaultName}.` : 'How logs and this page call it. No spaces.'}
            </p>
          </div>
          <Switch checked={p.enabled} onChange={(enabled) => setDraft(draft.with({ enabled }))} label="Start it now" />
          <p className="m-0 px-1 text-xs text-on-surface-variant">
            Everything else starts at its defaults: change it on the server&rsquo;s Settings page afterwards.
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
