import { useState, type FormEvent } from 'react'
import { api, type ListenerView, type ProtocolChange, type ProtocolChangePart } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { ProtocolMenu } from '../../domain/protocol'
import type { Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { Actions, Button, CatalogPicker, ErrorBanner, Loading, Muted, Note, Overline, Stack, Modal } from '../../primitives'
import { ProtocolDetails } from './new-server'
import { SavedBanner } from './setup-dialog'

/** How the preview says each kind of change, in this order. */
const ACTIONS: { action: ProtocolChangePart['action']; title: string }[] = [
  { action: 'changed', title: 'Changes' },
  { action: 'reset', title: 'Back to the new protocol’s default' },
  { action: 'cleared', title: 'Gone: the new protocol has none' },
  { action: 'kept', title: 'Kept' },
]

/** A part of a server as the preview names it. */
const PART: Record<ProtocolChangePart['part'], string> = {
  protocol: 'Protocol',
  options: 'Protocol settings',
  terminal: 'Terminal',
  application: 'Application',
  transport: 'Transport',
  kept: 'Also',
  accounts: 'Accounts',
}

/**
 * Change protocol, from the Overview's Protocol tile: the protocol picker
 * New server has (the server's own disabled), then what the server says
 * the change does (a dry run: POST /api/listeners/{id}/protocol?dry_run=1)
 * — what changes, what goes back to the new protocol's default, what goes,
 * what is kept, the accounts renamed and those that will not fit — then
 * Save, which applies the same rules on the server. Nothing is decided
 * here: control adapts the server, the dialog only shows it.
 */
export function ChangeProtocolDialog({
  server,
  onClose,
  onSaved,
}: {
  server: Server
  onClose: () => void
  /** Read the server (and its accounts) again after the change. */
  onSaved: () => void
}) {
  const catalog = useCatalog()
  const [proto, setProto] = useState('')
  const [preview, setPreview] = useState<ProtocolChange | null>(null)
  const [saved, setSaved] = useState<ListenerView | null>(null)
  const { busy, pending, error, setError, run } = useAction<'preview' | 'save'>()
  const current = server.view.proto
  const conns = server.view.conns
  const items = new ProtocolMenu(catalog, proto).items.map((it) =>
    it.value === current ? { ...it, disabled: true, reason: 'its protocol now' } : it,
  )

  const pick = (name: string) => {
    setProto(name)
    setPreview(null)
    setError('')
    void run('preview', async () => setPreview(await api.servers.changeProtocol(server.uid, name, true)))
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (proto === '' || preview === null) return
    await run('save', async () => {
      const pc = await api.servers.changeProtocol(server.uid, proto, false)
      onSaved()
      if (pc.server.state === 'running' || pc.server.state === 'disabled') onClose()
      else setSaved(pc.server)
    })
  }

  return (
    <Modal title="Change protocol" onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack gap={5}>
          <Muted>
            Now {catalog.protocolTitle(current)}. Another protocol keeps the server&rsquo;s name, bindings, connection
            limit, transport and character set; its settings start at the new protocol&rsquo;s defaults, and its terminal,
            application and accounts are adapted to what the new one has. You see what before saving.
          </Muted>
          <CatalogPicker
            label="New protocol"
            action={proto === '' ? 'Choose' : 'Change'}
            title="Choose a protocol"
            searchLabel="Find a protocol"
            empty="None yet"
            items={items}
            value={proto}
            onChange={pick}
            details={(it) => <ProtocolDetails item={it} catalog={catalog} />}
            disabled={pending || saved !== null}
          />
          {busy === 'preview' && <Loading />}
          {preview !== null && <Preview change={preview} />}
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
                <Button type="submit" busy={busy === 'save'} disabled={preview === null || pending}>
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

/** What the change does, by kind; then the accounts it touches. */
function Preview({ change }: { change: ProtocolChange }) {
  const renamed = change.accounts.filter((a) => (a.rename ?? '') !== '')
  const unfit = change.accounts.filter((a) => (a.problem ?? '') !== '')
  return (
    <Stack gap={4}>
      {ACTIONS.map(({ action, title }) => {
        const parts = change.changes.filter((c) => c.action === action)
        if (parts.length === 0) return null
        return (
          <section key={action} aria-label={title} className="flex flex-col gap-1">
            <Overline as="h3">{title}</Overline>
            <ul className="m-0 list-none p-0 text-sm">
              {parts.map((c, i) => (
                <li key={i} className="py-0.5">
                  <span className="text-on-surface-variant">{PART[c.part] ?? c.part}: </span>
                  <span className="text-on-surface">{c.text}</span>
                </li>
              ))}
            </ul>
          </section>
        )
      })}
      {renamed.length > 0 && (
        <Note>
          <p className="m-0">Renamed as the new protocol writes them:</p>
          <ul className="m-0 mt-1 list-disc pl-5">
            {renamed.map((a) => (
              <li key={a.id}>
                <span className="font-mono">{a.name}</span> becomes <span className="font-mono">{a.rename}</span>
              </li>
            ))}
          </ul>
        </Note>
      )}
      {unfit.length > 0 && (
        <Note tone="warn">
          <p className="m-0">
            {unfit.length === 1 ? 'One account does' : `${unfit.length} accounts do`} not fit: kept, but unable to sign in
            until fixed or removed (Accounts flags {unfit.length === 1 ? 'it' : 'them'}).
          </p>
          <ul className="m-0 mt-1 list-disc pl-5">
            {unfit.map((a) => (
              <li key={a.id}>
                <span className="font-mono">{a.name}</span>: {a.problem}
              </li>
            ))}
          </ul>
        </Note>
      )}
    </Stack>
  )
}
