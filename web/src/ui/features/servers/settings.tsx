import { useEffect, useState, type FormEvent } from 'react'
import { api, type ListenerView } from '../../../api/client'
import type { Catalog } from '../../domain/catalog'
import { Server, ServerDraft } from '../../domain/server'
import { useAction } from '../../hooks'
import { navigate, pathOf } from '../../route'
import { Banner, Button, DangerZone, ErrorBanner, UnsavedBar, useConfirm } from '../../primitives'
import { ServerEditor } from './editor'

/**
 * What is saved and what is being typed over it, held by the server's page
 * rather than by its Settings: an edit survives a look at the terminal or the
 * accounts and back. While nothing is changed, the form follows the server as
 * it is read again (another tab saving, the switch in the header).
 */
export function useServerDraft(data: ListenerView | null, catalog: Catalog) {
  const [base, setBase] = useState<ServerDraft | null>(null)
  const [draft, setDraft] = useState<ServerDraft | null>(null)
  const [saved, setSaved] = useState<ListenerView | null>(null)
  const dirty = draft !== null && base !== null && !draft.sameAs(base)

  useEffect(() => {
    if (data === null) return
    const next = ServerDraft.of(data, catalog)
    // An edit under way keeps what is typed: Save sends it all.
    if (draft === null || base === null || draft.sameAs(base)) {
      setBase(next)
      setDraft(next)
    }
    // Only a new read decides; the draft changing is the user typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, catalog])

  return {
    base,
    draft,
    dirty,
    saved,
    setDraft,
    setSaved,
    /** A save went through: what was sent is what is stored now. */
    stored(v: ListenerView) {
      const next = ServerDraft.of(v, catalog)
      setBase(next)
      setDraft(next)
      setSaved(v)
    },
    /**
     * Renamed from the header: what is stored is the base now, and an edit
     * under way is kept, its name following, so Save does not put the old
     * name back.
     */
    renamed(v: ListenerView) {
      const next = ServerDraft.of(v, catalog)
      setBase(next)
      setDraft(dirty && draft !== null ? draft.with({ name: v.name }) : next)
    },
    discard() {
      if (base !== null) setDraft(base)
    },
  }
}

export type ServerDraftState = ReturnType<typeof useServerDraft>

/**
 * /servers/<uid>/settings: its four choices (protocol, port, terminal,
 * application), its protocol's settings and its connections, with Save
 * and Discard on a bar while anything is changed, and removing it at the
 * bottom. A link to one of the choices (#terminal, from the Overview)
 * scrolls to it.
 */
export function ServerSettings({
  server,
  catalog,
  edit,
  accounts,
  onSaved,
}: {
  server: Server
  catalog: Catalog
  edit: ServerDraftState
  /** The server's account names, for a setting that names one. */
  accounts: readonly string[]
  /** Read the server again after a save. */
  onSaved: () => void
}) {
  const { draft, dirty, saved } = edit
  const data = server.view
  const confirm = useConfirm()
  const { pending, error, setError, run } = useAction()
  const hasAccounts = catalog.accountType(data.proto) !== undefined
  const ready = draft !== null
  useEffect(() => {
    const id = window.location.hash.slice(1)
    if (ready && id !== '') document.getElementById(id)?.scrollIntoView({ block: 'start' })
  }, [ready])
  if (draft === null) return null

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) {
      setError(problems.join(' '))
      return
    }
    edit.setSaved(null)
    await run('save', async () => {
      // Without "enabled": the switch is the authority on whether it is
      // open, and the server keeps what is stored.
      const { enabled: _, ...settings } = draft.toWire()
      edit.stored(await api.servers.update(server.uid, settings))
      onSaved()
    })
  }

  const remove = () =>
    void confirm({
      title: `Remove ${server.name}?`,
      body: (
        <p>
          It stops answering on {server.where} at once
          {data.conns > 0 ? `, and its ${data.conns} open connection${data.conns === 1 ? ' is' : 's are'} closed` : ''}. Its
          settings{hasAccounts ? ' and its accounts are' : ' are'} forgotten.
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
    <>
      {saved !== null && !dirty && <SavedBanner view={saved} />}
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-5">
        <ServerEditor
          draft={draft}
          onChange={edit.setDraft}
          catalog={catalog}
          accounts={accounts}
          stored={{ uid: server.uid, addrs: server.addrs }}
        />
        <ErrorBanner error={error} />
        {dirty && (
          <UnsavedBar busy={pending} onDiscard={edit.discard} label="Save and restart">
            Unsaved changes.{' '}
            <span className="text-on-surface-variant">
              Saving restarts the server
              {data.conns > 0 ? `: its ${data.conns} open connection${data.conns === 1 ? ' is' : 's are'} closed` : ''}.
            </span>
          </UnsavedBar>
        )}
      </form>

      <DangerZone
        title="Remove"
        action={
          <Button tone="error" variant="outlined" icon="delete" onClick={remove}>
            Remove server
          </Button>
        }
      >
        The server stops answering and its open connections are closed; its settings
        {hasAccounts ? ' and its accounts go' : ' go'} with it. To keep them, switch it off instead.
      </DangerZone>
    </>
  )
}

/** What a save came to: running again (on all its addresses or some), or stored but not open. */
export function SavedBanner({ view }: { view: ListenerView }) {
  if (view.state === 'failed') {
    return <Banner tone="warn">Saved, but it did not open: {view.error}</Banner>
  }
  if (view.state === 'disabled') return <Banner>Saved. It is switched off.</Banner>
  const where = new Server(view).where
  if (view.state === 'partial') {
    return (
      <Banner tone="warn">
        Saved and restarted, but not on every address: {view.error}. Listening on {where}.
      </Banner>
    )
  }
  return <Banner tone="ok">Saved and restarted: listening on {where}.</Banner>
}
