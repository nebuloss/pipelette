import { useState } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account } from '../../domain/account'
import type { Extension } from '../../domain/catalog'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { accountHref, navigate, serverHref } from '../../route'
import { AddButton, AppLink, Card, ErrorBanner, ListRow, Loading, Muted, Page, Stack } from '../../primitives'
import { NewAccount } from './new'
import { SignInChip, accountsTitle } from './parts'

/**
 * The accounts people sign in as, by server type: an SSH account signs in to
 * every SSH server, a telnet account to every telnet server. One section per
 * type with accounts, even an empty one, so where to add one is never a
 * question. Only pipelette knows them; none exists on the host.
 */
export default function Accounts() {
  const catalog = useCatalog()
  const [adding, setAdding] = useState<string | null>(null)
  const accounts = useLoader((signal) => api.accounts.list(signal))
  const servers = useLoader((signal) => api.servers.list(signal))
  const all = (accounts.data ?? []).map((a) => new Account(a))
  const listeners = (servers.data ?? []).map((s) => new Server(s))
  const types = catalog.accountTypes

  return (
    <Page>
      {adding !== null && (
        <NewAccount proto={adding} onClose={() => setAdding(null)} onCreated={(made) => navigate(accountHref(made.id))} />
      )}
      <ErrorBanner error={accounts.error || servers.error} />
      {accounts.loading && accounts.data === null ? (
        <Loading />
      ) : types.length === 0 ? (
        <Card>
          <Muted>No server type built into this pipelette has accounts.</Muted>
        </Card>
      ) : (
        types.map((t) => (
          <TypeSection
            key={t.name}
            type={t}
            accounts={all.filter((a) => a.proto === t.name)}
            servers={listeners.filter((s) => s.view.proto === t.name)}
            onAdd={() => setAdding(t.name)}
          />
        ))
      )}
      {/* An account of a type this binary no longer has: still listed, so it can be removed. */}
      <Orphans accounts={all.filter((a) => !types.some((t) => t.name === a.proto))} />
    </Page>
  )
}

/** One server type's accounts: which servers use them, the accounts, and Add. */
function TypeSection({
  type: t,
  accounts,
  servers,
  onAdd,
}: {
  type: Extension
  accounts: Account[]
  servers: Server[]
  onAdd: () => void
}) {
  return (
    <Card
      title={accountsTitle(t.name)}
      aside={<AddButton onClick={onAdd}>Add account</AddButton>}
      info={
        <>
          <p>
            Every {t.typeLabel} server knows these accounts, unless a server limits who signs in on its own page. The
            same name may exist on another type: that is a separate account.
          </p>
          <p>Changes apply to the next sign-in; sessions already open go on.</p>
        </>
      }
    >
      <Stack gap={3}>
        <UsedBy label={t.typeLabel} servers={servers} />
        {accounts.length === 0 ? (
          <Muted>No {t.typeLabel} accounts yet: nobody can sign in where a {t.typeLabel} server asks.</Muted>
        ) : (
          <Stack gap={2} as="ul">
            {accounts.map((a) => (
              <li key={a.id}>
                <AccountRow account={a} />
              </li>
            ))}
          </Stack>
        )}
      </Stack>
    </Card>
  )
}

/** "Used by ssh :22, ssh-legacy :2222", each a link; or that there is none. */
export function UsedBy({ label, servers }: { label: string; servers: Server[] }) {
  if (servers.length === 0) return <Muted>No {label} server yet.</Muted>
  return (
    <p className="m-0 text-sm text-on-surface-variant">
      Used by{' '}
      {servers.map((s, i) => (
        <span key={s.id}>
          {i > 0 && ', '}
          <AppLink href={serverHref(s.id)}>
            {s.name} {s.portLabel}
          </AppLink>
          {s.accountsOnly && <span> (some only)</span>}
        </span>
      ))}
    </p>
  )
}

/** An account in a list: its name, where it lands, and how it signs in. */
export function AccountRow({ account: a }: { account: Account }) {
  return <ListRow href={accountHref(a.id)} title={a.name} subtitle={a.landing} chips={<SignInChip account={a} />} />
}

function Orphans({ accounts }: { accounts: Account[] }) {
  if (accounts.length === 0) return null
  return (
    <Card title="Accounts of other types">
      <Stack gap={2} as="ul">
        {accounts.map((a) => (
          <li key={a.id}>
            <ListRow
              href={accountHref(a.id)}
              title={a.name}
              subtitle={`${a.typeLabel}: no such server type here`}
              chips={<SignInChip account={a} />}
            />
          </li>
        ))}
      </Stack>
    </Card>
  )
}
