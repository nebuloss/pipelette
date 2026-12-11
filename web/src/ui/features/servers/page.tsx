import { lazy, Suspense, useEffect, useState, type FormEvent } from 'react'
import { api, type ListenerView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account } from '../../domain/account'
import { landingTitle } from '../../domain/catalog'
import { Server, ServerDraft } from '../../domain/server'
import { useAction, useLoader } from '../../hooks'
import { navigate, pathOf, serverHref } from '../../route'
import {
  Actions,
  Banner,
  Button,
  Card,
  Chip,
  DangerZone,
  Empty,
  ErrorBanner,
  Figures,
  Loading,
  Page,
  Stat,
  StatGrid,
  UnsavedBar,
  Verbatim,
  useConfirm,
} from '../../primitives'
import { DetailHeader } from '../detail'
import { AccountsCard } from './accounts'
import { ServerEditor } from './editor'
import { EnableSwitch, POLL_MS, StateChip } from './parts'

// xterm.js is most of a bundle by itself: loaded with the first server page.
const TerminalCard = lazy(() => import('./terminal').then((m) => ({ default: m.TerminalCard })))

/** Every account, null until read; reload after one is added. */
function useAccounts() {
  const { data, reload } = useLoader((signal) => api.accounts.list(signal))
  return { accounts: data === null ? null : data.map((a) => new Account(a)), reload }
}

/** The names of one type's accounts, for a setting that names one (an `account` field). */
function namesOf(accounts: Account[] | null, proto: string): string[] {
  return (accounts ?? []).filter((a) => a.proto === proto).map((a) => a.name)
}

/**
 * /servers/<id> and /servers/new: a server, edited where it is shown
 * (ozone's site page, in claudication's surfaces). Its state on top, then
 * its settings as cards; change one and a bar offers Save and Discard. While
 * nothing is changed, the form follows the server as it is read again.
 */
export default function ServerPage({ id }: { id: number | null }) {
  return id === null ? <NewServer /> : <ExistingServer id={id} />
}

/** Adding a server: the editor, and Create. Its page opens on the outcome. */
function NewServer() {
  const catalog = useCatalog()
  const { accounts } = useAccounts()
  const [draft, setDraft] = useState(() => ServerDraft.blank(catalog))
  const { pending, error, setError, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) {
      setError(problems.join(' '))
      return
    }
    await run('create', async () => {
      const made = await api.servers.create(draft.toWire())
      navigate(serverHref(made.id))
    })
  }

  return (
    <Page>
      <DetailHeader kind="servers" id="new" title="New server" subtitle="A protocol on an address. It opens as soon as it is created." />
      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-5">
        <ServerEditor draft={draft} onChange={setDraft} catalog={catalog} accounts={namesOf(accounts, draft.proto)} creating />
        <ErrorBanner error={error} />
        <Actions end>
          <Button variant="outlined" onClick={() => navigate(pathOf('servers'))} disabled={pending}>
            Cancel
          </Button>
          <Button type="submit" busy={pending}>
            {pending ? 'Creating…' : 'Create server'}
          </Button>
        </Actions>
      </form>
    </Page>
  )
}

function ExistingServer({ id }: { id: number }) {
  const catalog = useCatalog()
  const { accounts, reload: reloadAccounts } = useAccounts()
  const confirm = useConfirm()
  const { data, error, loading, reload, refreshing, updatedAt, setError: setLoadError } = useLoader(
    (signal) => api.servers.get(id, signal),
    { deps: [id], every: POLL_MS },
  )
  // What is saved, and what is being typed over it.
  const [base, setBase] = useState<ServerDraft | null>(null)
  const [draft, setDraft] = useState<ServerDraft | null>(null)
  const [saved, setSaved] = useState<ListenerView | null>(null)
  const { pending, error: saveError, setError, run } = useAction()
  const dirty = draft !== null && base !== null && !draft.sameAs(base)

  // Follow the server while nothing is changed here: another tab saving,
  // the switch in the header.
  useEffect(() => {
    if (data === null) return
    const next = ServerDraft.of(data, catalog)
    if (draft === null || base === null || draft.sameAs(base)) {
      setBase(next)
      setDraft(next)
    }
    // Only a new read decides; the draft changing is the user typing.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [data, catalog])

  if (loading && data === null) return <Loading />
  if (data === null) {
    return (
      <Page>
        <ErrorBanner error={error} />
        <Empty>No such server: it may have been removed.</Empty>
      </Page>
    )
  }
  if (draft === null) return <Loading />
  const server = new Server(data)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) {
      setError(problems.join(' '))
      return
    }
    setSaved(null)
    await run('save', async () => {
      // The header's switch is the authority on whether it is open.
      const v = await api.servers.update(id, { ...draft.toWire(), enabled: data.enabled })
      const next = ServerDraft.of(v, catalog)
      setBase(next)
      setDraft(next)
      setSaved(v)
      setLoadError('')
      void reload()
    })
  }

  const remove = () =>
    void confirm({
      title: `Remove ${server.name}?`,
      body: (
        <p>
          It stops answering on {server.where} at once
          {data.conns > 0 ? `, and its ${data.conns} open connection${data.conns === 1 ? ' is' : 's are'} closed` : ''}. Its
          settings are forgotten.
        </p>
      ),
      confirmLabel: 'Remove server',
      tone: 'danger',
      action: async () => {
        await api.servers.remove(id)
        navigate(pathOf('servers'))
      },
    })

  return (
    <Page>
      <DetailHeader
        kind="servers"
        id={String(id)}
        title={server.name}
        subtitle={`${data.proto} · ${server.address.toString()}`}
        aside={
          <Figures>
            <StateChip server={server} />
            <EnableSwitch view={data} onChanged={() => void reload()} />
          </Figures>
        }
        freshness={{ updatedAt, refreshing, every: POLL_MS }}
      />
      <ErrorBanner error={error} />

      {saved !== null && !dirty && <SavedBanner view={saved} />}
      <StatusCard server={server} />
      <Suspense fallback={null}>
        <TerminalCard server={server} />
      </Suspense>
      <AccountsCard
        server={server}
        accounts={accounts}
        onChanged={() => void reload()}
        onAccountsChanged={() => void reloadAccounts()}
      />

      <form onSubmit={(e) => void submit(e)} className="flex flex-col gap-5">
        <ServerEditor
          draft={draft}
          onChange={setDraft}
          catalog={catalog}
          accounts={namesOf(accounts, draft.proto)}
          creating={false}
        />
        <ErrorBanner error={saveError} />
        {dirty && (
          <UnsavedBar busy={pending} onDiscard={() => base !== null && setDraft(base)} label="Save and restart">
            Unsaved changes.{' '}
            <span className="text-on-surface-variant">
              Saving restarts the server{data.conns > 0 ? `: its ${data.conns} open connection${data.conns === 1 ? ' is' : 's are'} closed` : ''}.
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
        The server stops answering and its open connections are closed. To keep its settings, switch it off instead.
      </DangerZone>
    </Page>
  )
}

/** What a save came to: running again, or stored but not open. */
function SavedBanner({ view }: { view: ListenerView }) {
  if (view.state === 'failed') {
    return <Banner tone="warn">Saved, but it did not open: {view.error}</Banner>
  }
  if (view.state === 'disabled') return <Banner>Saved. It is switched off.</Banner>
  return <Banner tone="ok">Saved and restarted: listening on {view.bound ?? view.addr}.</Banner>
}

/** Its state now: where it listens and since when, and its connections; or why it does not. */
function StatusCard({ server: s }: { server: Server }) {
  const v = s.view
  if (v.state === 'disabled') {
    return (
      <Card title="Status" aside={<Chip>off</Chip>}>
        <p className="m-0 text-sm text-on-surface-variant">
          Switched off: kept with its settings, but not listening. The switch above opens it.
        </p>
      </Card>
    )
  }
  if (v.state === 'failed') {
    const denied = /permission denied/i.test(v.error ?? '')
    const inUse = /address already in use/i.test(v.error ?? '')
    return (
      <Card title="Status" aside={<StateChip server={s} />}>
        <p className="mt-0 mb-3 text-sm text-on-surface">It should be listening on {v.addr}, and is not:</p>
        <Verbatim>{v.error ?? 'not running'}</Verbatim>
        {(denied || inUse) && (
          <p className="mt-3 mb-0 text-sm text-on-surface-variant">
            {denied
              ? 'Ports below 1024 need root or the CAP_NET_BIND_SERVICE capability. Choose a port from 1024 up, or give pipelette the capability.'
              : 'Another program, or another server here, already listens on that port. Choose another port.'}
          </p>
        )}
      </Card>
    )
  }
  return (
    <Card title="Status" aside={<StateChip server={s} />}>
      <StatGrid columns={5}>
        <Stat label="Listening on" value={<span className="font-mono text-base">{v.bound ?? v.addr}</span>} hint={since(v.since)} dense />
        <Stat label="Open" value={v.conns} hint={`of ${v.max_conns} at most`} dense />
        <Stat label="Accepted" value={v.total} hint="since it started" dense />
        <Stat label="Refused" value={v.refused} hint="over the limit" tone={v.refused > 0 ? 'warn' : undefined} dense />
        <Stat label="Lands in" value={<span className="text-base">{s.forcedBackend !== '' ? landingTitle(s.forcedBackend) : "account's own"}</span>} hint={`TERM ${v.term}`} dense />
      </StatGrid>
    </Card>
  )
}

/** "since 14:02", or the date too when it is not today's. */
function since(iso: string | undefined): string {
  if (iso === undefined || iso === '') return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const today = new Date().toDateString() === d.toDateString()
  return `since ${today ? d.toLocaleTimeString() : d.toLocaleString()}`
}
