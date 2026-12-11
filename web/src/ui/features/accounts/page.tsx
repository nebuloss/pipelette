import { useEffect, useState, type FormEvent } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account, AccountDraft, DEFAULT_BACKEND, type SshKey } from '../../domain/account'
import { useAction, useLoader } from '../../hooks'
import { navigate, pathOf } from '../../route'
import {
  Actions,
  Button,
  Card,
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
  Switch,
  TextArea,
  Tip,
  UnsavedBar,
  tile,
  useConfirm,
  ICON,
} from '../../primitives'
import { DetailHeader } from '../detail'
import { ExtensionSelect, OptionsForm } from '../options'
import { MethodChips } from './index'

/**
 * /accounts/<id>: how an account logs in — guest, password, keys — and what
 * it gets once logged in, each in its own card; renamed in its header.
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
        subtitle={`backend ${account.backendLabel}`}
        aside={
          <Figures>
            <MethodChips account={account} />
          </Figures>
        }
      />
      <ErrorBanner error={error} />
      {!account.canLogIn && (
        <Note tone="warn">
          This account cannot log in: give it a password or a key, or make it a guest.
        </Note>
      )}
      <LoginCard account={account} onChanged={changed} />
      <KeysCard account={account} onChanged={changed} />
      <SessionCard account={account} onChanged={changed} />
      <RemoveCard account={account} />
    </Page>
  )
}

/** Guest or not, and the password. */
function LoginCard({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const { busy, error, run } = useAction()
  const setGuest = async (guest: boolean) => {
    const write = () => api.accounts.update(a.id, a.draft(catalog).withGuest(guest).toWire()).then(onChanged)
    if (guest && a.view.has_password) {
      await confirm({
        title: `Make ${a.name} a guest?`,
        body: <p>A guest logs in with any password, so its own password is removed.</p>,
        confirmLabel: 'Make a guest',
        action: write,
      })
      return
    }
    await run('guest', write)
  }
  return (
    <Card title="Login">
      <Stack gap={4}>
        <div className={`${tile} px-4 py-3`}>
          <Switch
            checked={a.view.guest}
            onChange={(v) => void setGuest(v)}
            label="Guest"
            disabled={busy !== ''}
            info={<p>Logs in with any password, or none where the protocol allows it.</p>}
          />
        </div>
        <ErrorBanner error={error} />
        {a.view.guest ? (
          <Muted>A guest has no password of its own.</Muted>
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
      body: <p>{a.name} then logs in only with its keys{a.keys.length === 0 ? ', and it has none' : ''}.</p>,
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
        {!a.view.has_password && <Muted>No password: it does not log in with one.</Muted>}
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
          {k.shortType} {k.comment !== '' ? `“${k.comment}”` : k.excerpt} no longer logs in as {a.name}.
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
    <Card title="SSH keys" info={<p>Public keys that log in as this account over SSH, in authorized_keys format.</p>}>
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

/** What it gets once logged in: its backend and that backend's settings. */
function SessionCard({ account: a, onChanged }: { account: Account; onChanged: () => void }) {
  const catalog = useCatalog()
  const [base, setBase] = useState(() => a.draft(catalog))
  const [draft, setDraft] = useState(base)
  const { pending, error, setError, run } = useAction()
  const dirty = !draft.sameAs(base)

  // Follow the account while nothing is changed here (a rename, the guest switch).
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
    // Name and guest as they are now: only the backend is this card's.
    const body = { ...AccountDraft.of(a.view, catalog).toWire(), backend: draft.toWire().backend, backend_options: draft.toWire().backend_options }
    const ok = await run('save', () => api.accounts.update(a.id, body))
    if (ok) {
      setBase(draft)
      onChanged()
    }
  }

  return (
    <Card title="Session" info={<p>What it gets once logged in, unless the server it logs in to forces a backend.</p>}>
      <form onSubmit={(e) => void submit(e)}>
        <Stack gap={4}>
          <ExtensionSelect
            label="Backend"
            value={draft.backend}
            extensions={catalog.backends}
            onChange={(name) => setDraft(draft.withBackend(name, catalog))}
            none={{ label: `Default (${DEFAULT_BACKEND})` }}
          />
          {draft.backend !== '' && (
            <div className="border-l-2 border-outline-variant pl-4">
              <OptionsForm
                model={draft.backendOptions}
                onChange={(m) => setDraft(draft.withBackendOptions(m))}
                empty={`${draft.backend} has no settings.`}
              />
            </div>
          )}
          <ErrorBanner error={error} />
          {dirty && <UnsavedBar busy={pending} onDiscard={() => setDraft(base)} />}
        </Stack>
      </form>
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
          It can no longer log in. Sessions already open go on; a server that logs everyone in as {a.name} refuses
          connections until it is changed.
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
