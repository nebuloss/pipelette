import { useState, type FormEvent, type ReactNode } from 'react'
import { api, type ListenerView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { LandingMenu } from '../../domain/landing'
import { ServerDraft, type Server } from '../../domain/server'
import { shapeProtocolField } from '../../domain/server-terminal'
import { useAction } from '../../hooks'
import { Actions, Button, Card, ErrorBanner, KeyValue, Modal, Muted, Stack } from '../../primitives'
import { OptionsForm } from '../options'
import { SavedBanner } from './settings'
import { ApplicationFields, PortFields, TerminalFields, serverNone, type SetupSection } from './setup'

/**
 * What the Overview edits in a dialog: one of the four choices (the
 * protocol's being its settings, the protocol itself is kept), or the
 * application's settings alone.
 */
export type SetupPart = SetupSection | 'app-settings'

/**
 * One part of a server's setup, edited in a dialog from its Overview: the
 * same section the Settings page and the New server dialog draw, on a copy
 * of what is stored, saved from the dialog (Save restarts the server). A
 * save refused stays in the dialog with why; one that saved but left the
 * server not listening everywhere says so before it is closed.
 */
export function SetupDialog({
  server,
  part,
  accounts,
  onClose,
  onSaved,
}: {
  server: Server
  part: SetupPart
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
            {protoTitle} over {draft.transport.toUpperCase()}: a server keeps its protocol and transport. Its settings:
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
    case 'port':
      title = draft.plain.addrs.length > 1 ? 'Ports' : 'Port'
      body = <PortFields catalog={catalog} draft={draft} onChange={setDraft} stored={{ uid: server.uid, addrs: server.addrs }} />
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
 * account's settings are on its page. `onEdit` absent: not editable here
 * (unsaved changes in Settings).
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
