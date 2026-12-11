import { useEffect, useState, type FormEvent } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account, AccountDraft, type SshKey } from '../../domain/account'
import { openAccessPhrase } from '../../domain/catalog'
import { Server } from '../../domain/server'
import { useAction, useLoader } from '../../hooks'
import { navigate, pathOf, serverHref } from '../../route'
import {
  Actions,
  AppLink,
  Button,
  Card,
  Chip,
  DangerZone,
  Empty,
  ErrorBanner,
  Field,
  Figures,
  IconButton,
  Loading,
  Muted,
  Note,
  Page,
  Stack,
  TextArea,
  Tip,
  UnsavedBar,
  tile,
  useConfirm,
  ICON,
} from '../../primitives'
import { DetailHeader } from '../detail'
import { LandingChoice, SignInChip, SignInChoice } from './parts'

/**
 * /accounts/<id>: an account of one server type — how it signs in, its keys
 * where the type takes keys, where it lands, and how it fares on each server
 * of its type — each in its own card; renamed in its header.
 */
export default function AccountPage({ id }: { id: number }) {
  const catalog = useCatalog()
  const { data, error, loading, reload } = useLoader((signal) => api.accounts.get(id, signal), { deps: [id] })
  if (loading && data === null) return <Loading />
  if (data === null) {
    return (
      <Page>
        <ErrorBanner error={error} />
        <Empty>No such account: it may have been removed.</Empty>
      </Page>
    )
  }
  const account = new Account(data)
  const changed = () => void reload()
  // Keys are an SSH thing: a type without them shows no keys card. One that
  // has some anyway (stored before) still shows them, so they can go.
  const keys = catalog.acceptsKeys(account.proto) || account.keys.length > 0

  return (
    <Page>
      <DetailHeader
        kind="accounts"
        id={String(id)}
        title={account.name}
        rename={{
          value: account.name,
          label: 'Account name',
          onSave: async (name) => {
            await api.accounts.update(id, account.draft(catalog).withName(name).toWire())
            changed()
          },
        }}
        subtitle={`${account.typeLabel} account · ${account.landing}`}
        aside={
          <Figures>
            <SignInChip account={account} />
          </Figures>
        }
      />
      <ErrorBanner error={error} />
      {!account.canLogIn && (
        <Note tone="warn">
          This account cannot sign in: give it a password{keys ? ' or a key' : ''}, or open access.
        </Note>
      )}
      <SignInCard account={account} onChanged={changed} />
      {keys && <KeysCard account={account} onChanged={changed} />}
      <LandsInCard account={account} onChanged={changed} />
      <WhereCard account={account} />
      <RemoveCard account={account} />
    </Page>
  )
}

/** Password or open access, and the password itself. */
function SignInCard({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const { busy, error, run } = useAction()
  const setOpen = async (open: boolean) => {
    if (open === a.open) return
    const write = () => api.accounts.update(a.id, a.draft(catalog).withGuest(open).toWire()).then(onChanged)
    if (open && a.view.has_password) {
      await confirm({
        title: `Open access for ${a.name}?`,
        body: <p>Anyone may then sign in as {a.name} ({openAccessPhrase(a.proto)}), so its password is removed.</p>,
        confirmLabel: 'Open access',
        action: write,
      })
      return
    }
    await run('open', write)
  }
  return (
    <Card title="Sign-in">
      <Stack gap={4}>
        <SignInChoice
          proto={a.proto}
          keys={catalog.acceptsKeys(a.proto)}
          open={a.open}
          onChange={(v) => void setOpen(v)}
          disabled={busy !== ''}
        />
        <ErrorBanner error={error} />
        {a.open ? (
          <Muted>Open access needs no password of its own.</Muted>
        ) : (
          <PasswordForm account={a} onChanged={onChanged} />
        )}
      </Stack>
    </Card>
  )
}

/** Setting, changing or removing the password. */
function PasswordForm({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const confirm = useConfirm()
  const [open, setOpen] = useState(!a.view.has_password)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const { pending, error, setError, run } = useAction()
  useEffect(() => setOpen(!a.view.has_password), [a.view.has_password])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password === '') return setError('Type the new password.')
    if (password !== repeat) return setError('The two passwords do not match.')
    const ok = await run('set', () => api.accounts.setPassword(a.id, password))
    if (ok) {
      setPassword('')
      setRepeat('')
      setOpen(false)
      onChanged()
    }
  }
  const remove = () =>
    void confirm({
      title: 'Remove the password?',
      body: (
        <p>
          {a.keys.length > 0
            ? `${a.name} then signs in only with its keys.`
            : `${a.name} then has no way to sign in.`}
        </p>
      ),
      confirmLabel: 'Remove password',
      tone: 'danger',
      action: async () => {
        await api.accounts.setPassword(a.id, '')
        onChanged()
      },
    })

  if (!open) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex-1 text-sm text-on-surface">A password is set.</span>
        <Button variant="tonal" onClick={() => setOpen(true)}>
          Change password
        </Button>
        <Button variant="outlined" tone="error" onClick={remove}>
          Remove
        </Button>
      </div>
    )
  }
  return (
    <form onSubmit={(e) => void submit(e)}>
      <Stack gap={3}>
        {!a.view.has_password && <Muted>No password yet: it does not sign in with one.</Muted>}
        <div className="flex flex-wrap gap-4">
          <Field label="New password" type="password" value={password} onChange={setPassword} autoComplete="new-password" grow />
          <Field label="Repeat password" type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" grow />
        </div>
        <ErrorBanner error={error} />
        <Actions end>
          {a.view.has_password && (
            <Button variant="outlined" onClick={() => setOpen(false)} disabled={pending}>
              Cancel
            </Button>
          )}
          <Button type="submit" busy={pending}>
            {a.view.has_password ? 'Change password' : 'Set password'}
          </Button>
        </Actions>
      </Stack>
    </form>
  )
}

/** The SSH public keys it logs in with: each removable, and one more pasted in. */
function KeysCard({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const confirm = useConfirm()
  const [line, setLine] = useState('')
  const { pending, error, setError, run } = useAction()
  const add = async (e: FormEvent) => {
    e.preventDefault()
    if (line.trim() === '') return setError('Paste a public key: one line of authorized_keys.')
    const ok = await run('add', () => api.accounts.addKey(a.id, line.trim()))
    if (ok) {
      setLine('')
      onChanged()
    }
  }
  const remove = (k: SshKey) =>
    void confirm({
      title: 'Remove this key?',
      body: (
        <p>
          {k.shortType} {k.comment !== '' ? `“${k.comment}”` : k.excerpt} no longer signs in as {a.name}.
        </p>
      ),
      confirmLabel: 'Remove key',
      tone: 'danger',
      action: async () => {
        await api.accounts.removeKey(a.id, k.id)
        onChanged()
      },
    })

  return (
    <Card title="SSH keys" info={<p>Public keys that sign in as this account, in authorized_keys format.</p>}>
      <Stack gap={4}>
        {a.keys.length === 0 ? (
          <Muted>No keys.</Muted>
        ) : (
          <Stack gap={2} as="ul">
            {a.keys.map((k) => (
              <li key={k.id} className={`${tile} flex items-center gap-3 px-4 py-2.5`}>
                <svg viewBox="0 0 24 24" aria-hidden className="size-5 shrink-0 fill-current text-on-surface-variant">
                  <path d={ICON.key} />
                </svg>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm font-medium text-on-surface">{k.comment !== '' ? k.comment : k.shortType}</div>
                  <Tip tip={k.view.line} block>
                    <div className="truncate font-mono text-xs text-on-surface-variant">
                      {k.shortType} {k.excerpt}
                    </div>
                  </Tip>
                </div>
                <IconButton label="Remove this key" tone="error" onClick={() => remove(k)}>
                  <path d={ICON.delete} />
                </IconButton>
              </li>
            ))}
          </Stack>
        )}
        <form onSubmit={(e) => void add(e)}>
          <Stack gap={3}>
            <TextArea label="Add a key" value={line} onChange={setLine} rows={2} mono placeholder="ssh-ed25519 AAAA… me@laptop" />
            <ErrorBanner error={error} />
            <Actions end>
              <Button type="submit" variant="tonal" icon="add" busy={pending}>
                Add key
              </Button>
            </Actions>
          </Stack>
        </form>
      </Stack>
    </Card>
  )
}

/** Where a session lands once signed in: the backend and its settings. */
function LandsInCard({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const catalog = useCatalog()
  const [base, setBase] = useState(() => a.draft(catalog))
  const [draft, setDraft] = useState(base)
  const { pending, error, setError, run } = useAction()
  const dirty = !draft.sameAs(base)

  // Follow the account while nothing is changed here (a rename, the sign-in choice).
  useEffect(() => {
    const next = a.draft(catalog)
    if (draft.sameAs(base)) setDraft(next)
    setBase(next)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [a.view, catalog])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) return setError(problems.join(' '))
    // Name and sign-in as they are now: only the landing is this card's.
    const body = { ...AccountDraft.of(a.view, catalog).toWire(), backend: draft.toWire().backend, backend_options: draft.toWire().backend_options }
    const ok = await run('save', () => api.accounts.update(a.id, body))
    if (ok) {
      setBase(draft)
      onChanged()
    }
  }

  return (
    <Card
      title="Lands in"
      info={<p>Where a session goes once signed in (its backend), unless the server it signs in to sets its own.</p>}
    >
      <form onSubmit={(e) => void submit(e)}>
        <Stack gap={4}>
          <LandingChoice
            catalog={catalog}
            value={draft.backend}
            onChange={(name) => setDraft(draft.withBackend(name, catalog))}
            options={draft.backendOptions}
            onOptionsChange={(m) => setDraft(draft.withBackendOptions(m))}
          />
          <ErrorBanner error={error} />
          {dirty && <UnsavedBar busy={pending} onDiscard={() => setDraft(base)} />}
        </Stack>
      </form>
    </Card>
  )
}

/**
 * How it fares on each server of its type: signs in, or why not (switched
 * off, login off, not among the server's accounts), and where the server
 * sends it instead of its own landing.
 */
function WhereCard({ account: a }: { account: Account }) {
  const catalog = useCatalog()
  const { data, error, loading } = useLoader((signal) => api.servers.list(signal))
  const servers = (data ?? []).filter((s) => s.proto === a.proto).map((s) => new Server(s))
  return (
    <Card title="Where it works" info={<p>Every {a.typeLabel} server knows this account, unless it limits who signs in.</p>}>
      <ErrorBanner error={error} className="mb-3" />
      {loading && data === null ? (
        <Loading />
      ) : servers.length === 0 ? (
        <Muted>No {a.typeLabel} server yet: add one on the Servers page.</Muted>
      ) : (
        <Stack gap={2} as="ul">
          {servers.map((s) => {
            const st = a.on(s, catalog)
            return (
              <li key={s.id} className={`${tile} flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5`}>
                <span className="min-w-0 flex-1 text-sm">
                  <AppLink href={serverHref(s.id)} strong>
                    {s.name}
                  </AppLink>{' '}
                  <span className="text-on-surface-variant">{s.where}</span>
                </span>
                <Chip tone={st.tone}>{st.label}</Chip>
              </li>
            )
          })}
        </Stack>
      )}
    </Card>
  )
}

function RemoveCard({ account: a }: { account: Account }) {
  const confirm = useConfirm()
  const remove = () =>
    void confirm({
      title: `Remove ${a.name}?`,
      body: (
        <p>
          It can no longer sign in to {a.typeLabel} servers. Sessions already open go on. Accounts with the same name
          on other server types are not touched.
        </p>
      ),
      confirmLabel: 'Remove account',
      tone: 'danger',
      action: async () => {
        await api.accounts.remove(a.id)
        navigate(pathOf('accounts'))
      },
    })
  return (
    <DangerZone
      title="Remove"
      action={
        <Button tone="error" variant="outlined" icon="delete" onClick={remove}>
          Remove account
        </Button>
      }
    >
      The account, its password and its keys are forgotten.
    </DangerZone>
  )
}
