import { lazy, Suspense, useEffect } from 'react'
import { ApiError, api, type ListenerView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account } from '../../domain/account'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { describeItem, nameItem } from '../../names'
import { redirect, segments, serverHref, pathOf, type ServerPageId } from '../../route'
import { Banner, Empty, ErrorBanner, Figures, InlineLink, Loading, Page } from '../../primitives'
import { DetailHeader } from '../detail'
import { AccountPage, AccountsCard } from './accounts'
import { LogsCard } from '../logs'
import { ServerOverview } from './overview'
import { RequestsCard } from './requests'
import { EnableSwitch, POLL_MS, StateChip } from './parts'
import { ServerSettings, useServerDraft } from './settings'

// xterm.js is most of a bundle by itself: loaded with the Terminal page.
const SessionsCard = lazy(() => import('./sessions').then((m) => ({ default: m.SessionsCard })))
const SessionPage = lazy(() => import('./sessions').then((m) => ({ default: m.SessionPage })))

/** A server's accounts, null until read; reload after a change. */
function useAccounts(id: string) {
  const { data, error, reload } = useLoader((signal) => api.accounts.of(id, signal), { deps: [id] })
  return { accounts: data === null ? null : data.map((a) => new Account(a)), error, reload }
}

/** The account names, for a setting that names one (an `account` field). */
function namesOf(accounts: Account[] | null): string[] {
  return (accounts ?? []).map((a) => a.name)
}

/**
 * /servers/<uid> with its pages: Overview, Accounts,
 * Terminal, Settings (route.ts, SERVER_PAGES). The rail lists them; this
 * reads the server and its accounts once for all of them, so moving between
 * them neither waits nor polls twice, and an unsaved edit in Settings is still
 * there after a look at another page.
 */
export default function ServerPage({
  id,
  page,
  account = null,
  session = null,
}: {
  /** As the path names it: its UID, or its row number from an older URL. */
  id: string
  page: ServerPageId
  /** On Accounts: one account's page, by the id in the path. */
  account?: string | null
  /** On Terminal: one session's page, by its id. */
  session?: string | null
}) {
  return <ExistingServer id={id} page={page} account={account} session={session} />
}

function ExistingServer({
  id,
  page,
  account,
  session,
}: {
  id: string
  page: ServerPageId
  account: string | null
  session: string | null
}) {
  const catalog = useCatalog()
  const { accounts, error: accountsError, reload: reloadAccounts } = useAccounts(id)
  const { data, error, loading, reload, refreshing, updatedAt, setError: setLoadError } = useLoader(
    (signal) => api.servers.get(id, signal),
    { deps: [id], every: POLL_MS },
  )
  const edit = useServerDraft(data, catalog)

  // An older URL by row number moves to the UID, page and all.
  const uid = data?.uid
  useEffect(() => {
    if (uid === undefined || uid === id) return
    const [top, , ...rest] = segments(window.location.pathname)
    redirect(pathOf(top ?? 'servers', uid, ...rest))
  }, [id, uid])

  // The rail's heading: its state and address, and no Accounts entry for a
  // type without accounts.
  const proto = data?.proto
  const hasAccounts = proto !== undefined && catalog.accountType(proto) !== undefined
  // The trail's name for it, the header being on some pages only.
  const loadedName = data?.name
  useEffect(() => {
    if (loadedName !== undefined) nameItem('servers', id, loadedName)
  }, [id, loadedName])
  useEffect(() => {
    if (data === null) return
    const s = new Server(data)
    describeItem('servers', id, {
      status: { label: s.stateLabel, tone: s.tone },
      detail: `${data.proto} · ${s.where}`,
      without: hasAccounts ? [] : ['accounts'],
    })
  }, [id, data, hasAccounts])

  if (loading && data === null) return <Loading />
  if (data === null) {
    return (
      <Page>
        <ErrorBanner error={error} />
        <Empty>No such server: it may have been removed.</Empty>
      </Page>
    )
  }
  const server = new Server(data)

  return (
    <Page>
      {/* The server's own header — its name to rename, its state and its
          switch — on its Overview and Settings only: on its accounts, its
          requests or its terminal, the trail and the rail name it. */}
      {(page === '' || page === 'settings') && (
        <DetailHeader
          kind="servers"
          id={id}
          title={server.name}
          rename={{
            value: server.name,
            label: 'Server name',
            // The stored settings go back as they are, so a rename changes the
            // name alone; an unsaved edit in Settings is kept, under the new
            // name. The running server is renamed in place.
            onSave: async (name) => {
              let v: ListenerView
              try {
                v = await api.servers.update(server.uid, server.renamed(name))
              } catch (err) {
                if (err instanceof ApiError && err.status === 409) throw new Error('A server already has this name.')
                throw err
              }
              edit.renamed(v)
              setLoadError('')
              void reload()
            },
          }}
          subtitle={`${data.proto} · ${server.address.toString()}`}
          aside={
            <Figures>
              <StateChip server={server} />
              {/* Switching it on and off is the Overview's. */}
              {page === '' && <EnableSwitch view={data} onChanged={() => void reload()} />}
            </Figures>
          }
          freshness={{ updatedAt, refreshing, every: POLL_MS }}
        />
      )}
      <ErrorBanner error={error} />
      {edit.dirty && page !== 'settings' && page !== '' && (
        <Banner tone="warn">
          Its settings have unsaved changes: <InlineLink href={serverHref(server.uid, 'settings')}>back to Settings</InlineLink> to
          save or discard them.
        </Banner>
      )}

      {page === '' && (
        <>
          <ServerOverview server={server} />
          <ServerSettings
            part="overview"
            server={server}
            catalog={catalog}
            edit={edit}
            accounts={namesOf(accounts)}
            onSaved={() => {
              setLoadError('')
              void reload()
            }}
          />
        </>
      )}
      {page === 'accounts' &&
        (account === null ? (
          <AccountsCard server={server} accounts={accounts} error={accountsError} onChanged={() => void reloadAccounts()} />
        ) : (
          <AccountPage
            server={server}
            id={account}
            accounts={accounts}
            error={accountsError}
            onChanged={() => void reloadAccounts()}
          />
        ))}
      {page === 'requests' && <RequestsCard server={server} />}
      {page === 'logs' && <LogsCard server={server} />}
      {page === 'sessions' && (
        <Suspense fallback={<Loading />}>
          {session === null ? <SessionsCard server={server} accounts={accounts} /> : <SessionPage server={server} id={session} />}
        </Suspense>
      )}
      {page === 'settings' && (
        <ServerSettings
          server={server}
          catalog={catalog}
          edit={edit}
          accounts={namesOf(accounts)}
          onSaved={() => {
            setLoadError('')
            void reload()
          }}
        />
      )}
    </Page>
  )
}
