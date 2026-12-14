import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import type { Account, SignInMethod, SshKey } from '../../domain/account'
import { landingPhrase, openAccessPhrase } from '../../domain/catalog'
import { nameProblem, type Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { nameItem } from '../../names'
import { accountHref, navigate, serverHref } from '../../route'
import {
  Actions,
  Button,
  Card,
  Chip,
  ErrorBanner,
  Field,
  ICON,
  IconButton,
  InlineLink,
  Loading,
  Muted,
  Note,
  Section,
  Stack,
  TextArea,
  Tip,
  tile,
  follow,
  useConfirm,
} from '../../primitives'
import { LandingChoice, SignInChip, SignInChoice } from './account-parts'
import { NewAccount } from './new-account'

/**
 * The people who sign in on a server: its own accounts, made here and gone
 * with it. Nobody for a type without accounts, or with its login off.
 * Otherwise one row per account, each a link to its own page
 * (/servers/<id>/accounts/<account>): name, sign-in, landing.
 */
export function AccountsCard({
  server: s,
  accounts,
  error,
  onChanged,
}: {
  server: Server
  /** This server's accounts, null until read. */
  accounts: Account[] | null
  error: string
  /** Read the accounts again after a change. */
  onChanged: () => void
}) {
  const catalog = useCatalog()
  const [adding, setAdding] = useState(false)
  const proto = s.view.proto

  if (catalog.accountType(proto) === undefined) {
    return (
      <Card title="Accounts">
        <Muted>This server type has no accounts.</Muted>
      </Card>
    )
  }
  if (s.loginOff(catalog)) {
    const kept = accounts?.length ?? 0
    return (
      <Card title="Accounts">
        <Note>
          <p>
            Login is off: every connection runs as <span className="font-mono">{s.runsAs(catalog)}</span> and lands in{' '}
            {landingPhrase(s.forcedBackend)}.
          </p>
          <p>
            Switch the login prompt on in the {proto} settings (<InlineLink href={serverHref(s.id, 'settings')}>Settings</InlineLink>) to use accounts
            {kept > 0 ? ` (this server keeps ${kept} for then)` : ''}.
          </p>
        </Note>
      </Card>
    )
  }

  const list = accounts ?? []
  return (
    <Card
      title="Accounts"
      aside={accounts !== null && <Chip>{`${list.length} account${list.length === 1 ? '' : 's'}`}</Chip>}
      info={
        <>
          <p>Who signs in on this server. They are its own: removing the server removes them.</p>
          <p>Changes apply to the next sign-in; sessions already open go on.</p>
        </>
      }
    >
      {adding && (
        <NewAccount
          server={s}
          onClose={() => setAdding(false)}
          onCreated={(made) => {
            onChanged()
            navigate(accountHref(s.id, made.id))
          }}
        />
      )}
      <Stack gap={4}>
        {s.forcedBackend !== '' && (
          <Note>
            This server sends every session to {landingPhrase(s.forcedBackend)}, whatever each account says it lands in.
          </Note>
        )}
        <ErrorBanner error={error} />
        {accounts === null ? (
          error === '' && <Loading />
        ) : list.length === 0 ? (
          <Muted>No accounts yet: nobody can sign in.</Muted>
        ) : (
          <Stack gap={2} as="ul">
            {list.map((a) => (
              <AccountRow key={a.id} account={a} server={s} />
            ))}
          </Stack>
        )}
        <Actions>
          <Button variant="tonal" icon="add" onClick={() => setAdding(true)}>
            Add account
          </Button>
        </Actions>
      </Stack>
    </Card>
  )
}

/** One account: its name, how it signs in and where it lands; a link to its page. */
function AccountRow({ account: a, server: s }: { account: Account; server: Server }) {
  const landing = s.forcedBackend !== '' ? `lands in ${landingPhrase(s.forcedBackend)} (this server's choice)` : a.landing
  const href = accountHref(s.id, a.id)
  return (
    <li className={tile}>
      <a
        href={href}
        onClick={follow(href)}
        className="state-layer flex w-full flex-wrap items-center gap-x-4 gap-y-1 rounded-md3-l px-4 py-3 text-left no-underline"
      >
        <span className="min-w-0 flex-1 basis-48">
          <span className="block truncate font-medium text-on-surface">{a.name}</span>
          <span className="block truncate text-xs text-on-surface-variant">{landing}</span>
        </span>
        <SignInChip account={a} proto={s.view.proto} />
        <span aria-hidden className="grid size-9 place-items-center text-on-surface-variant">
          <svg viewBox="0 0 24 24" className="size-5 fill-current">
            <path d="M10 6 8.59 7.41 13.17 12l-4.58 4.59L10 18l6-6z" />
          </svg>
        </span>
      </a>
    </li>
  )
}

/**
 * /servers/<id>/accounts/<account>: one account, its name in the trail. Read
 * from the server's accounts, which the server's page holds for all its
 * pages; once removed, back to the list.
 */
export function AccountPage({
  server: s,
  id,
  accounts,
  error,
  onChanged,
}: {
  server: Server
  id: number
  accounts: Account[] | null
  error: string
  onChanged: () => void
}) {
  const a = accounts?.find((x) => x.id === id)
  useEffect(() => {
    if (a !== undefined) nameItem('accounts', String(id), a.name)
  }, [id, a])
  if (accounts === null) return error !== '' ? <ErrorBanner error={error} /> : <Loading />
  if (a === undefined) {
    return (
      <Card title="Account">
        <Muted>
          No such account on {s.name}: it may have been removed. <InlineLink href={serverHref(s.id, 'accounts')}>All accounts</InlineLink>
        </Muted>
      </Card>
    )
  }
  return (
    <Card title={a.name} aside={<SignInChip account={a} proto={s.view.proto} />}>
      <AccountEditor account={a} server={s} onChanged={onChanged} />
    </Card>
  )
}

/** Everything about one account, each part saved on its own. */
function AccountEditor({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const catalog = useCatalog()
  const keys = catalog.acceptsKeys(s.view.proto)
  return (
    <Stack gap={6}>
      {!a.canLogIn && (
        <Note tone="warn">
          This account cannot sign in: give it a password{keys ? ' or a key' : ''}, or open access.
        </Note>
      )}
      <NameForm account={a} server={s} onChanged={onChanged} />
      {/* The choice carries its own label, "Signs in with". */}
      <SignInPart account={a} server={s} onChanged={onChanged} />
      <Section title="Lands in">
        <LandingPart account={a} server={s} onChanged={onChanged} />
      </Section>
      <RemovePart account={a} server={s} onChanged={onChanged} />
    </Stack>
  )
}

/** Renaming: unique on this server. */
function NameForm({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const [name, setName] = useState(a.name)
  const { pending, error, setError, run } = useAction()
  useEffect(() => setName(a.name), [a.name])
  const dirty = name.trim() !== a.name

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problem = nameProblem(name, { required: true })
    if (problem !== '') return setError(problem)
    const rename = async () => {
      try {
        await api.accounts.update(a.id, { name: name.trim() })
      } catch (err) {
        if (err instanceof ApiError && err.status === 409) {
          throw new Error(`${s.name} already has an account named ${name.trim()}.`)
        }
        throw err
      }
    }
    if (await run('rename', rename)) onChanged()
  }
  return (
    <form onSubmit={(e) => void submit(e)}>
      <Stack gap={2}>
        <div className="flex flex-wrap items-center gap-3">
          <Field label="Name" value={name} onChange={setName} grow />
          {dirty && (
            <>
              <Button variant="text" onClick={() => setName(a.name)} disabled={pending}>
                Discard
              </Button>
              <Button type="submit" busy={pending}>
                Rename
              </Button>
            </>
          )}
        </div>
        <ErrorBanner error={error} />
      </Stack>
    </form>
  )
}

/**
 * How it signs in, one way at a time: the list, then the chosen way's own
 * form. Choosing only shows the form; saving it (a password set, a key
 * added, open access confirmed) makes it the account's one way in, and the
 * others are removed.
 */
function SignInPart({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const { busy, error } = useAction()
  const proto = s.view.proto
  const [method, setMethod] = useState<SignInMethod>(a.method)
  useEffect(() => setMethod(a.method), [a.method])

  // Leaving open access before a password or key is saved.
  const closeAccess = async () => {
    if (a.open) await api.accounts.update(a.id, { guest: false })
  }
  const dropKeys = async () => {
    for (const k of a.keys) await api.accounts.removeKey(a.id, k.id)
  }
  const openAccess = () =>
    void confirm({
      title: `Open access for ${a.name}?`,
      body: (
        <p>
          Anyone may then sign in as {a.name} ({openAccessPhrase(proto)}).
          {a.hasPassword || a.keys.length > 0 ? ' Its password and keys are removed.' : ''}
        </p>
      ),
      confirmLabel: 'Open access',
      action: async () => {
        await dropKeys()
        await api.accounts.update(a.id, { guest: true })
        onChanged()
      },
    })

  return (
    <Stack gap={4}>
      <SignInChoice
        proto={proto}
        keys={catalog.acceptsKeys(proto)}
        value={method}
        onChange={setMethod}
        disabled={busy !== ''}
      />
      <ErrorBanner error={error} />
      {method === 'password' && (
        <PasswordForm
          account={a}
          onChanged={onChanged}
          before={async () => {
            await closeAccess()
            await dropKeys()
          }}
        />
      )}
      {method === 'key' && (
        <KeysPart
          account={a}
          onChanged={onChanged}
          before={async () => {
            await closeAccess()
            if (a.hasPassword) await api.accounts.setPassword(a.id, '')
          }}
        />
      )}
      {method === 'open' &&
        (a.open ? (
          <Muted>Open access: no password, anyone may sign in as {a.name}.</Muted>
        ) : (
          <Actions>
            <Button variant="tonal" onClick={openAccess} busy={busy !== ''}>
              Give open access
            </Button>
            <Muted>Until then it signs in as before.</Muted>
          </Actions>
        ))}
      {method !== a.method && method !== 'open' && (
        <Muted>Until you save it, {a.name} signs in as before.</Muted>
      )}
    </Stack>
  )
}

/** Setting, changing or removing the password. */
function PasswordForm({
  account: a,
  onChanged,
  before,
}: {
  account: Account
  onChanged: () => void
  /** Run before the password is set: what makes it the one way in. */
  before: () => Promise<void>
}) {
  const confirm = useConfirm()
  const [editing, setEditing] = useState(!a.hasPassword)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const { pending, error, setError, run } = useAction()
  useEffect(() => setEditing(!a.hasPassword), [a.hasPassword])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password === '') return setError('Type the new password.')
    if (password !== repeat) return setError('The two passwords do not match.')
    const ok = await run('set', async () => {
      await before()
      await api.accounts.setPassword(a.id, password)
    })
    if (ok) {
      setPassword('')
      setRepeat('')
      setEditing(false)
      onChanged()
    }
  }
  const remove = () =>
    void confirm({
      title: 'Remove the password?',
      body: <p>{a.keys.length > 0 ? `${a.name} then signs in only with its keys.` : `${a.name} then has no way to sign in.`}</p>,
      confirmLabel: 'Remove password',
      tone: 'danger',
      action: async () => {
        await api.accounts.setPassword(a.id, '')
        onChanged()
      },
    })

  if (!editing) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <span className="flex-1 text-sm text-on-surface">A password is set.</span>
        <Button variant="tonal" onClick={() => setEditing(true)}>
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
        {!a.hasPassword && <Muted>No password yet: it does not sign in with one.</Muted>}
        <div className="flex flex-wrap gap-4">
          <Field label="New password" type="password" value={password} onChange={setPassword} autoComplete="new-password" grow />
          <Field label="Repeat password" type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" grow />
        </div>
        <ErrorBanner error={error} />
        <Actions end>
          {a.hasPassword && (
            <Button variant="outlined" onClick={() => setEditing(false)} disabled={pending}>
              Cancel
            </Button>
          )}
          <Button type="submit" busy={pending}>
            {a.hasPassword ? 'Change password' : 'Set password'}
          </Button>
        </Actions>
      </Stack>
    </form>
  )
}

/** The SSH public keys it signs in with: each removable, and one more pasted in. */
function KeysPart({
  account: a,
  onChanged,
  before,
}: {
  account: Account
  onChanged: () => void
  /** Run before a key is added: what makes keys the one way in. */
  before: () => Promise<void>
}) {
  const confirm = useConfirm()
  const [line, setLine] = useState('')
  const { pending, error, setError, run } = useAction()
  const add = async (e: FormEvent) => {
    e.preventDefault()
    if (line.trim() === '') return setError('Paste a public key: one line of authorized_keys.')
    const ok = await run('add', async () => {
      await before()
      await api.accounts.addKey(a.id, line.trim())
    })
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
    <Stack gap={3}>
      {a.keys.length === 0 ? (
        <Muted>No keys.</Muted>
      ) : (
        <Stack gap={2} as="ul">
          {a.keys.map((k) => (
            <li key={k.id} className="flex items-center gap-3 rounded-md3-l bg-surface-container px-4 py-2.5">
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
  )
}

/** Where a session lands once signed in: the backend and its settings. */
function LandingPart({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const catalog = useCatalog()
  const [base, setBase] = useState(() => a.landingDraft(catalog))
  const [draft, setDraft] = useState(base)
  const { pending, error, setError, run } = useAction()
  const dirty = !draft.sameAs(base)

  // Follow the account as it is read again while nothing is changed here.
  useEffect(() => {
    const next = a.landingDraft(catalog)
    if (draft.sameAs(base)) setDraft(next)
    setBase(next)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [a.view, catalog])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors()
    if (problems.length > 0) return setError(problems.join(' '))
    if (await run('save', () => api.accounts.update(a.id, draft.toWire()))) {
      setBase(draft)
      onChanged()
    }
  }

  return (
    <form onSubmit={(e) => void submit(e)}>
      <Stack gap={4}>
        {s.forcedBackend !== '' && (
          <Muted>Kept with the account; this server sends every session to {landingPhrase(s.forcedBackend)} instead.</Muted>
        )}
        <LandingChoice catalog={catalog} draft={draft} onChange={setDraft} disabled={pending} />
        <ErrorBanner error={error} />
        {dirty && (
          <Actions end>
            <Button variant="text" onClick={() => setDraft(base)} disabled={pending}>
              Discard
            </Button>
            <Button type="submit" busy={pending}>
              Save
            </Button>
          </Actions>
        )}
      </Stack>
    </form>
  )
}

function RemovePart({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const confirm = useConfirm()
  const remove = () =>
    void confirm({
      title: `Remove ${a.name}?`,
      body: (
        <p>
          It can no longer sign in to {s.name}; its password and keys are forgotten. Sessions already open go on.
        </p>
      ),
      confirmLabel: 'Remove account',
      tone: 'danger',
      action: async () => {
        await api.accounts.remove(a.id)
        onChanged()
        navigate(serverHref(s.id, 'accounts'))
      },
    })
  return (
    <Actions>
      <Button tone="error" variant="outlined" icon="delete" onClick={remove}>
        Remove account
      </Button>
    </Actions>
  )
}
