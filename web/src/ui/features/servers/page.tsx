import { lazy, Suspense, useEffect } from 'react'
import { ApiError, api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account } from '../../domain/account'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { describeItem, nameItem } from '../../names'
import { pathOf, type ServerPageId } from '../../route'
import { Empty, ErrorBanner, ErrorState, Figures, InlineLink, Loading, Page } from '../../primitives'
import { DetailHeader } from '../detail'
import { AccountPage, AccountsCard } from './accounts'
import { LogsCard } from '../logs'
import { ServerOverview } from './overview'
import { RequestsCard } from './requests'
import { EnableSwitch, POLL_MS, StateChip } from './parts'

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
 * /servers/<uid> with its pages: Overview, Accounts, Connections,
 * Sessions, Logs (route.ts, SERVER_PAGES). The rail lists them; this reads
 * the server and its accounts once for all of them, so moving between them
 * neither waits nor polls twice. There is no Settings page: the Overview
 * edits everything, a dialog per part.
 */
export default function ServerPage({
  id,
  page,
  account = null,
  session = null,
}: {
  /** Its UID, as the path names it. */
  id: string
  page: ServerPageId
  /** On Accounts: one account's page, by the id in the path. */
  account?: string | null
  /** On Sessions: one session's page, by its id. */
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

  // The rail's heading: its state and address, and only the pages its
  // protocol has: no Accounts for one without accounts (unless some are
  // kept from the protocol it had before), no Sessions for one whose
  // connections are not terminal sessions (the catalog says, never the
  // protocol's name).
  const proto = data?.proto
  const hasAccounts = proto !== undefined && (catalog.accountType(proto) !== undefined || (accounts?.length ?? 0) > 0)
  const hasSessions = data === null || new Server(data).runsSessions(catalog)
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
      detail: `${catalog.protocolTitle(data.proto)} · ${s.where}`,
      without: [...(hasAccounts ? [] : ['accounts' as const]), ...(hasSessions ? [] : ['sessions' as const])],
    })
  }, [id, data, hasAccounts, hasSessions, catalog])

  if (loading && data === null) return <Loading />
  if (data === null) {
    // Not found is an answer; anything else (pipelette restarting, the
    // network) is worth another try, not a claim that the server is gone.
    return (
      <Page>
        {error === '' || /^not found/i.test(error) ? (
          <Empty>
            No such server: it may have been removed. <InlineLink href={pathOf('servers')}>All servers</InlineLink>
          </Empty>
        ) : (
          <ErrorState message={error} onRetry={() => void reload()} />
        )}
      </Page>
    )
  }
  const server = new Server(data)

  return (
    <Page>
      {/* The server's own header — its name to rename, its state and its
          switch — on its Overview only: on its accounts, its requests or
          its terminal, the trail and the rail name it. */}
      {page === '' && (
        <DetailHeader
          kind="servers"
          id={id}
          title={server.name}
          rename={{
            value: server.name,
            label: 'Server name',
            // The stored settings go back as they are, so a rename changes the
            // name alone. The running server is renamed in place.
            onSave: async (name) => {
              try {
                await api.servers.update(server.uid, server.renamed(name))
              } catch (err) {
                if (err instanceof ApiError && err.status === 409) throw new Error('A server already has this name.')
                throw err
              }
              setLoadError('')
              void reload()
            },
          }}
          subtitle={`${catalog.protocolTitle(data.proto)} server`}
          aside={
            <Figures>
              <StateChip server={server} />
              <EnableSwitch view={data} onChanged={() => void reload()} />
            </Figures>
          }
          freshness={{ updatedAt, refreshing, every: POLL_MS }}
        />
      )}
      <ErrorBanner error={error} />

      {page === '' && (
        <ServerOverview
          server={server}
          accounts={namesOf(accounts)}
          onSaved={() => {
            setLoadError('')
            void reload()
            // A protocol change may rename or flag accounts.
            void reloadAccounts()
          }}
        />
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
    </Page>
  )
}
