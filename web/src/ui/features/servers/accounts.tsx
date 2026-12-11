import { useEffect, useState, type FormEvent } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import type { Account } from '../../domain/account'
import { landingPhrase, typeLabel } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { accountHref } from '../../route'
import {
  Actions,
  AppLink,
  Button,
  Card,
  Checkbox,
  ChoiceCards,
  Chip,
  ErrorBanner,
  Muted,
  Note,
  Stack,
  tile,
} from '../../primitives'
import { AccountRow } from '../accounts'
import { NewAccount } from '../accounts/new'
import { SignInChip, accountsTitle } from '../accounts/parts'

type Mode = 'all' | 'only'

/** The selection being edited: every account of the type, or only some. */
type Selection = { only: boolean; ids: number[] }

const sameSelection = (a: Selection, b: Selection) =>
  a.only === b.only && [...a.ids].sort().join() === [...b.ids].sort().join()

/**
 * Who signs in on a server: nobody for a type without accounts, or with its
 * login off; otherwise the accounts of its type — all of them, those added
 * later too, or only the ones ticked here. The accounts are shared with every
 * server of the type; only the selection is this server's.
 *
 * Saved on its own (accounts_only and accounts, with the server as stored),
 * apart from the settings form: that form never sends the selection, so the
 * one cannot undo the other.
 */
export function AccountsCard({
  server: s,
  accounts,
  onChanged,
  onAccountsChanged,
}: {
  server: Server
  /** Every account; this card keeps its type's. */
  accounts: Account[] | null
  onChanged: () => void
  onAccountsChanged: () => void
}) {
  const catalog = useCatalog()
  const proto = s.view.proto
  const type = catalog.accountType(proto)
  const label = typeLabel(proto)
  const [adding, setAdding] = useState(false)
  const saved: Selection = { only: s.accountsOnly, ids: s.accountIds }
  const [draft, setDraft] = useState<Selection>(saved)
  const [base, setBase] = useState<Selection>(saved)
  const { pending, error, setError, run } = useAction()
  const savedKey = `${saved.only}:${saved.ids.join()}`

  // Follow the server as it is read again while nothing is changed here.
  useEffect(() => {
    if (sameSelection(draft, base)) setDraft(saved)
    setBase(saved)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [savedKey])

  if (type === undefined) {
    return (
      <Card title="Sign-in">
        <Muted>This server type has no accounts: anyone who connects is served.</Muted>
      </Card>
    )
  }
  if (s.loginOff(catalog)) {
    const lands = s.forcedBackend !== '' ? s.forcedBackend : ''
    return (
      <Card title="Sign-in">
        <Note>
          <p>
            Login is off: every connection runs as <span className="font-mono">{s.runsAs(catalog)}</span> and lands in{' '}
            {landingPhrase(lands)}. Nobody signs in, so which {label} accounts may sign in does not matter here.
          </p>
          <p>Switch the login prompt on in the {proto} settings below to use accounts.</p>
        </Note>
      </Card>
    )
  }

  const mine = (accounts ?? []).filter((a) => a.proto === proto)
  const allowed = draft.only ? mine.filter((a) => draft.ids.includes(a.id)).length : mine.length
  const dirty = !sameSelection(draft, base)
  const toggle = (id: number, on: boolean) =>
    setDraft({ ...draft, ids: on ? [...draft.ids.filter((x) => x !== id), id] : draft.ids.filter((x) => x !== id) })

  const save = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    const ok = await run('save', () => api.servers.update(s.id, s.withAccounts(catalog, draft.only, draft.ids)))
    if (ok) {
      setBase(draft)
      onChanged()
    }
  }

  // Added from here while only some sign in: the new account is meant for
  // this server, so it joins the selection.
  const created = async (id: number) => {
    onAccountsChanged()
    if (s.accountsOnly) {
      await run('add', () => api.servers.update(s.id, s.withAccounts(catalog, true, [...s.accountIds, id])))
      onChanged()
    }
  }

  return (
    <Card
      title={`${label} sign-in`}
      aside={accounts !== null && <Chip>{`${allowed} of ${mine.length} account${mine.length === 1 ? '' : 's'}`}</Chip>}
      info={
        <p>
          {accountsTitle(proto)} are shared by every {label} server; changing one changes it everywhere. Which of them may
          sign in is this server&rsquo;s own choice.
        </p>
      }
    >
      {adding && (
        <NewAccount proto={proto} onClose={() => setAdding(false)} onCreated={(made) => void created(made.id)} />
      )}
      <form onSubmit={(e) => void save(e)}>
        <Stack gap={4}>
          {s.forcedBackend !== '' && (
            <Note>
              This server sends every session to {landingPhrase(s.forcedBackend)}, whatever each account says it lands
              in.
            </Note>
          )}
          <ChoiceCards<Mode>
            label="Who may sign in"
            value={draft.only ? 'only' : 'all'}
            onChange={(m) => setDraft({ ...draft, only: m === 'only' })}
            options={[
              { id: 'all', title: `All ${label} accounts`, description: 'Including the ones added later.' },
              { id: 'only', title: 'Only these', description: 'The accounts ticked below; one added later is not.' },
            ]}
          />
          {mine.length === 0 ? (
            <Muted>No {label} accounts yet: nobody can sign in.</Muted>
          ) : draft.only ? (
            <Stack gap={2} as="ul">
              {mine.map((a) => (
                <li key={a.id} className={`${tile} flex flex-wrap items-center gap-x-3 gap-y-1 py-1.5 pr-4 pl-2`}>
                  <Checkbox
                    checked={draft.ids.includes(a.id)}
                    onChange={(on) => toggle(a.id, on)}
                    label={`Allow ${a.name}`}
                    quiet
                  />
                  <span className="min-w-0 flex-1">
                    <AppLink href={accountHref(a.id)} strong>
                      {a.name}
                    </AppLink>
                    <span className="block truncate text-xs text-on-surface-variant">{a.landing}</span>
                  </span>
                  <SignInChip account={a} />
                </li>
              ))}
            </Stack>
          ) : (
            <Stack gap={2} as="ul">
              {mine.map((a) => (
                <li key={a.id}>
                  <AccountRow account={a} />
                </li>
              ))}
            </Stack>
          )}
          {draft.only && allowed === 0 && mine.length > 0 && (
            <Note tone="warn">No account is ticked: nobody can sign in on this server.</Note>
          )}
          <ErrorBanner error={error} />
          <Actions>
            <Button variant="tonal" icon="add" onClick={() => setAdding(true)}>
              Add {label} account
            </Button>
            {dirty && (
              <>
                <span className="flex-1" />
                <Button variant="text" onClick={() => setDraft(base)} disabled={pending}>
                  Discard
                </Button>
                <Button type="submit" busy={pending}>
                  Save and restart
                </Button>
              </>
            )}
          </Actions>
        </Stack>
      </form>
    </Card>
  )
}
