import { lazy, Suspense, useEffect } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account } from '../../domain/account'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { describeItem } from '../../names'
import { serverHref, type ServerPageId } from '../../route'
import { Banner, Empty, ErrorBanner, Figures, InlineLink, Loading, Page } from '../../primitives'
import { DetailHeader } from '../detail'
import { AccountPage, AccountsCard } from './accounts'
import { ServerOverview } from './overview'
import { RequestsCard } from './requests'
import { EnableSwitch, POLL_MS, StateChip } from './parts'
import { ServerSettings, useServerDraft } from './settings'

// xterm.js is most of a bundle by itself: loaded with the Terminal page.
const TerminalCard = lazy(() => import('./terminal').then((m) => ({ default: m.TerminalCard })))

/** A server's accounts, null until read; reload after a change. */
function useAccounts(id: number) {
  const { data, error, reload } = useLoader((signal) => api.accounts.of(id, signal), { deps: [id] })
  return { accounts: data === null ? null : data.map((a) => new Account(a)), error, reload }
}

/** The account names, for a setting that names one (an `account` field). */
function namesOf(accounts: Account[] | null): string[] {
  return (accounts ?? []).map((a) => a.name)
}

/**
 * /servers/new, and /servers/<id> with its pages: Overview, Accounts,
 * Terminal, Settings (route.ts, SERVER_PAGES). The rail lists them; this
 * reads the server and its accounts once for all of them, so moving between
 * them neither waits nor polls twice, and an unsaved edit in Settings is still
 * there after a look at another page.
 */
export default function ServerPage({
  id,
  page,
  account = null,
}: {
  id: number
  page: ServerPageId
  /** On Accounts: one account's page, by id. */
  account?: number | null
}) {
  return <ExistingServer id={id} page={page} account={account} />
}

function ExistingServer({ id, page, account }: { id: number; page: ServerPageId; account: number | null }) {
  const catalog = useCatalog()
  const { accounts, error: accountsError, reload: reloadAccounts } = useAccounts(id)
  const { data, error, loading, reload, refreshing, updatedAt, setError: setLoadError } = useLoader(
    (signal) => api.servers.get(id, signal),
    { deps: [id], every: POLL_MS },
  )
  const edit = useServerDraft(data, catalog)

  // The rail's heading: its state and address, and no Accounts entry for a
  // type without accounts.
  const proto = data?.proto
  const hasAccounts = proto !== undefined && catalog.accountType(proto) !== undefined
  useEffect(() => {
    if (data === null) return
    const s = new Server(data)
    describeItem('servers', String(id), {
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
      {edit.dirty && page !== 'settings' && (
        <Banner tone="warn">
          Its settings have unsaved changes: <InlineLink href={serverHref(id, 'settings')}>back to Settings</InlineLink> to
          save or discard them.
        </Banner>
      )}

      {page === '' && <ServerOverview server={server} />}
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
      {page === 'terminal' && (
        <Suspense fallback={<Loading />}>
          <TerminalCard server={server} accounts={accounts} />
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
