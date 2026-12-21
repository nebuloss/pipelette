import { useState, type FormEvent, type ReactNode } from 'react'
import { api, type ListenerView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import { LandingMenu } from '../../domain/landing'
import { SUGGESTED_MAX_CONNS, Server, ServerDraft } from '../../domain/server'
import { shapeProtocolField } from '../../domain/server-terminal'
import { useAction } from '../../hooks'
import { navigate, pathOf } from '../../route'
import {
  Actions,
  Banner,
  Button,
  Card,
  ErrorBanner,
  Field,
  InlineLink,
  KeyValue,
  Modal,
  Muted,
  Overline,
  Segmented,
  Stack,
  useConfirm,
} from '../../primitives'
import { Advanced, OptionsForm } from '../options'
import { ApplicationFields, BindingFields, CHANGE_PROTOCOL, TerminalFields, serverNone, type SetupSection } from './setup'

/**
 * What the Overview edits in a dialog: one of the four choices (the
 * protocol's being its settings), another protocol (change-protocol.tsx),
 * the application's settings alone, or the connection (the transport's
 * settings and the server's own connection limit). There is no Settings
 * page: everything a server has is edited from one of these.
 */
export type SetupPart = SetupSection | typeof CHANGE_PROTOCOL | 'app-settings' | 'connection'

/** Every part, by the id a link names it by (/servers/<uid>#<part>). */
export const SERVER_DIALOGS: readonly SetupPart[] = [
  'protocol',
  CHANGE_PROTOCOL,
  'bindings',
  'terminal',
  'application',
  'app-settings',
  'connection',
]

/**
 * The part a location's hash opens, or null. The Settings page's anchors
 * are still read (#port was the bindings' card), so bookmarks and links
 * made before it went still land on the right dialog.
 */
export function partOfHash(hash: string): SetupPart | null {
  let id = hash.replace(/^#/, '')
  try {
    id = decodeURIComponent(id)
  } catch {
    return null
  }
  if (id === 'port' || id === 'ports' || id === 'binding') return 'bindings'
  return SERVER_DIALOGS.find((p) => p === id) ?? null
}

/**
 * One part of a server, edited in a dialog from its Overview: the same
 * section the New server dialog draws, on a copy of what is stored, saved
 * from the dialog (Save restarts the server). A save refused stays in the
 * dialog with why; one that saved but left the server not listening on
 * every binding says so before it is closed.
 */
export function SetupDialog({
  server,
  part,
  accounts,
  onClose,
  onSaved,
}: {
  server: Server
  part: Exclude<SetupPart, typeof CHANGE_PROTOCOL>
  /** The server's account names, for a setting that names one. */
  accounts: readonly string[]
  onClose: () => void
  /** Read the server again after a save. */
  onSaved: () => void
}) {
  const catalog = useCatalog()
  const [initial] = useState(() => ServerDraft.of(server.view, catalog))
  const [draft, setDraft] = useState(initial)
  const [saved, setSaved] = useState<ListenerView | null>(null)
  const { pending, error, setError, run } = useAction()
  const proto = draft.protocol(catalog)
  const protoTitle = proto?.title ?? draft.proto
  const conns = server.view.conns

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) return setError(problems.join(' '))
    await run('save', async () => {
      // Without "enabled": the switch is the authority on whether it is open.
      const { enabled: _, ...settings } = draft.toWire()
      const v = await api.servers.update(server.uid, settings)
      onSaved()
      if (v.state === 'running' || v.state === 'disabled') onClose()
      else setSaved(v)
    })
  }

  let title: string
  let body: ReactNode
  switch (part) {
    case 'protocol':
      title = `${protoTitle} settings`
      body = (
        <Stack gap={4}>
          <Muted>
            {protoTitle} over {draft.transport.toUpperCase()}. Its settings (another protocol: Change protocol, on the
            Overview):
          </Muted>
          <OptionsForm
            model={draft.protoOptions}
            onChange={(m) => setDraft(draft.withProtoOptions(m))}
            accounts={accounts}
            empty="This protocol has no settings."
            shape={(f) => shapeProtocolField(draft, f)}
          />
        </Stack>
      )
      break
    case 'bindings':
      title = 'Bindings'
      body = (
        <BindingFields catalog={catalog} draft={draft} onChange={setDraft} stored={{ uid: server.uid, addrs: server.addrs }} />
      )
      break
    case 'terminal':
      title = 'Terminal'
      body = <TerminalFields catalog={catalog} draft={draft} onChange={setDraft} withCharset disabled={pending} />
      break
    case 'application':
      title = 'Application'
      body = (
        <ApplicationFields catalog={catalog} draft={draft} onChange={setDraft} accounts={accounts} withSettings disabled={pending} />
      )
      break
    case 'app-settings':
      title = `${catalog.landingTitle(draft.backend)} settings`
      body = (
        <OptionsForm
          model={draft.backendOptions}
          onChange={(m) => setDraft(draft.withBackendOptions(m))}
          accounts={accounts}
          empty="No settings."
        />
      )
      break
    case 'connection': {
      const transport = catalog.extension(KIND.transport, draft.transport)
      // A transport without settings (TCP): the limit alone, not folded away.
      const settings = !draft.transportOptions.empty
      title = 'Connection'
      body = settings ? (
        <Stack gap={4}>
          <Muted>
            How connections are accepted: {draft.transport.toUpperCase()}
            {transport !== undefined ? ` (${transport.summary})` : ''}, chosen when the server was made; its settings, and
            how many at once.
          </Muted>
          <OptionsForm model={draft.transportOptions} onChange={(m) => setDraft(draft.withTransportOptions(m))} />
          <Advanced count={1} set={draft.plain.maxConns.trim() === '' ? 0 : 1}>
            <MaxConnsField draft={draft} onChange={setDraft} />
          </Advanced>
        </Stack>
      ) : (
        <MaxConnsField draft={draft} onChange={setDraft} />
      )
      break
    }
  }

  return (
    <Modal title={title} onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack gap={5}>
          {body}
          <ErrorBanner error={error} />
          {saved !== null && <SavedBanner view={saved} />}
          <Actions end>
            <span className="mr-auto min-w-0 text-xs text-on-surface-variant">
              Saving restarts the server
              {conns > 0 ? `: its ${conns} open connection${conns === 1 ? ' is' : 's are'} closed` : ''}.
            </span>
            {saved !== null ? (
              <Button onClick={onClose}>Close</Button>
            ) : (
              <>
                <Button variant="outlined" onClick={onClose} disabled={pending}>
                  Cancel
                </Button>
                <Button type="submit" busy={pending} disabled={draft.sameAs(initial)}>
                  Save
                </Button>
              </>
            )}
          </Actions>
        </Stack>
      </form>
    </Modal>
  )
}

/** How many settings the Application settings card lists before "and N more". */
const SHOWN_SETTINGS = 6

/**
 * The Overview's Application settings card: the server's application and
 * its settings that differ from their defaults (from its options
 * manifest, res/options.json: each as its short name and value), with an
 * Edit opening them in a dialog. An application with no manifest has "No
 * settings" and nothing to edit; with "the account's choice", each
 * account's settings are on its page.
 */
export function ApplicationSettingsCard({ server, onEdit }: { server: Server; onEdit?: () => void }) {
  const catalog = useCatalog()
  const draft = ServerDraft.of(server.view, catalog)
  const backend = draft.backend
  if (!(draft.protocol(catalog)?.runsEmulation ?? true)) return null
  const none = serverNone(catalog, server.view.proto)
  const chosen = new LandingMenu(catalog, backend, none, server.view.proto).chosen
  const options = draft.backendOptions
  const changes = backend === '' ? [] : options.changes
  const shown = changes.slice(0, SHOWN_SETTINGS)
  const editable = backend !== '' && !options.empty && onEdit !== undefined

  let content: ReactNode
  if (backend === '') {
    content = <Muted>{none.label}: each account&rsquo;s application and its settings are on the account&rsquo;s page.</Muted>
  } else if (options.empty) {
    content = <Muted>No settings: {chosen?.title ?? backend} runs as it is.</Muted>
  } else if (changes.length === 0) {
    content = <Muted>Defaults: every setting as {chosen?.title ?? backend} starts.</Muted>
  } else {
    content = (
      <Stack gap={2}>
        <KeyValue items={shown.map(([l, v]) => [l, v])} />
        {changes.length > shown.length && <Muted size="xs">and {changes.length - shown.length} more</Muted>}
      </Stack>
    )
  }
  return (
    <Card
      title="Application settings"
      aside={
        editable ? (
          <Button variant="text" size="sm" icon="advanced" onClick={onEdit}>
            Edit
          </Button>
        ) : undefined
      }
    >
      <Stack gap={2}>
        {backend !== '' && <div className="text-base text-on-surface">{chosen?.title ?? backend}</div>}
        {content}
      </Stack>
    </Card>
  )
}

/**
 * Connections at most: none of its own (the global limit only, max_conns
 * 0), or a number. The global limit, in Settings, always applies.
 */
function MaxConnsField({ draft, onChange }: { draft: ServerDraft; onChange: (d: ServerDraft) => void }) {
  const own = draft.plain.maxConns.trim() !== ''
  return (
    <div>
      <Stack gap={2}>
        <Overline as="h3">Connections at most</Overline>
        <Segmented
          label="Connections at most"
          value={own ? 'own' : 'none'}
          onChange={(v) => onChange(draft.with({ maxConns: v === 'own' ? String(SUGGESTED_MAX_CONNS) : '' }))}
          options={[
            { id: 'none', label: 'No limit of its own', content: 'No limit of its own' },
            { id: 'own', label: 'A number', content: 'A number' },
          ]}
        />
        {own && (
          <div className="w-full sm:w-56">
            <Field
              label="Connections at most"
              type="number"
              value={draft.plain.maxConns}
              onChange={(maxConns) => onChange(draft.with({ maxConns }))}
            />
          </div>
        )}
      </Stack>
      <p className="m-0 mt-1 px-4 text-xs leading-relaxed text-on-surface-variant">
        This server's connections at once; more are refused, and counted. The global limit, every server together (
        <InlineLink href={pathOf('settings')}>Settings</InlineLink>, Limits), always applies as well. A limit of its own
        tests how a client handles a refusal, or keeps a client's reconnect loop from taking every place.
      </p>
    </div>
  )
}

/**
 * The Overview's Server card: how its connections are accepted (the
 * transport, its settings that differ from their defaults) and how many
 * at once, with a Change opening the Connection dialog; and removing the
 * server, confirmed first. Its name and its switch are in the page's
 * header, where they are read.
 */
export function ServerCard({ server, onEdit }: { server: Server; onEdit: () => void }) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const v = server.view
  const draft = ServerDraft.of(v, catalog)
  const transport = catalog.extension(KIND.transport, draft.transport)
  const hasAccounts = catalog.accountType(v.proto) !== undefined
  const changes = draft.transportOptions.changes
  const own = v.max_conns !== undefined && v.max_conns > 0
  const rows: [string, ReactNode][] = [
    [
      'Transport',
      <>
        {draft.transport.toUpperCase()}
        {transport !== undefined && <span className="text-on-surface-variant"> · {transport.summary}</span>}
      </>,
    ],
    ...changes.map(([l, val]): [string, ReactNode] => [l, val]),
    ['At most', own ? `${v.max_conns} connections at once` : 'no limit of its own (the global one applies)'],
  ]

  const remove = () =>
    void confirm({
      title: `Remove ${server.name}?`,
      body: (
        <p>
          It stops answering at once ({server.where})
          {v.conns > 0 ? `, and its ${v.conns} open connection${v.conns === 1 ? ' is' : 's are'} closed` : ''}. Its
          settings{hasAccounts ? ' and its accounts are' : ' are'} forgotten. To keep them, switch it off instead.
        </p>
      ),
      confirmLabel: 'Remove server',
      tone: 'danger',
      action: async () => {
        await api.servers.remove(server.uid)
        navigate(pathOf('servers'))
      },
    })

  return (
    <Card
      title="Server"
      aside={
        <Button variant="text" size="sm" icon="advanced" onClick={onEdit}>
          Connection
        </Button>
      }
    >
      <Stack gap={4}>
        <KeyValue items={rows} />
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-outline-variant pt-3">
          <Button tone="error" variant="outlined" size="sm" icon="delete" onClick={remove}>
            Remove server
          </Button>
          <span className="text-xs text-on-surface-variant">
            Its open connections are closed; its settings{hasAccounts ? ' and accounts go' : ' go'} with it.
          </span>
        </div>
      </Stack>
    </Card>
  )
}

/** What a save came to: running again (on all its bindings or some), or stored but not open. */
export function SavedBanner({ view }: { view: ListenerView }) {
  if (view.state === 'failed') {
    return <Banner tone="warn">Saved, but it did not open: {view.error}</Banner>
  }
  if (view.state === 'disabled') return <Banner>Saved. It is switched off.</Banner>
  const where = new Server(view).where
  if (view.state === 'partial') {
    return (
      <Banner tone="warn">
        Saved and restarted, but not on every binding: {view.error}. Listening on {where}.
      </Banner>
    )
  }
  return <Banner tone="ok">Saved and restarted: listening on {where}.</Banner>
}
