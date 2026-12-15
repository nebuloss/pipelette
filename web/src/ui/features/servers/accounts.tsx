import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api, type AccountFormInfo } from '../../../api/client'
import { useCatalog } from '../../catalog'
import type { Account, SshKey } from '../../domain/account'
import type { Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { nameItem } from '../../names'
import { accountHref, navigate, serverHref } from '../../route'
import {
  Actions,
  Button,
  Card,
  Chip,
  EditableTitle,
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
import { EmulationModal, EmulationSummary } from '../emulation'
import { SignInChip, accountPlace, accountTermNote, noPasswordMeans } from './account-parts'
import { NewAccount } from './new-account'

/**
 * The people who sign in on a server: its own accounts, made here and gone
 * with it. Nobody for a type without accounts. Otherwise one row per
 * account, each a link to its own page (/servers/<uid>/accounts/<account-uid>):
 * name, how it signs in, emulation. With the login off, every connection
 * runs as one of them, said first and marked in the list.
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
  const form = catalog.accountForm(proto)

  if (form === undefined) {
    return (
      <Card title="Accounts">
        <Muted>This server type has no accounts: anyone who connects is served.</Muted>
      </Card>
    )
  }
  const off = s.loginOff(catalog)
  const runsAs = off ? s.runsAs : ''
  const list = accounts ?? []
  const runner = list.find((a) => a.name === runsAs)
  return (
    <Card
      title="Accounts"
      aside={accounts !== null && <Chip>{`${list.length} account${list.length === 1 ? '' : 's'}`}</Chip>}
      info={
        <>
          <p>Who signs in on this server. They are its own: removing the server removes them.</p>
          <p>An account is a name and an optional password{form.keys != null ? ', and SSH keys' : ''}. Without a password, anyone who knows the name logs on.</p>
          <p>Changes apply to the next sign-in; sessions already open go on.</p>
        </>
      }
    >
      {adding && (
        <NewAccount
          server={s}
          form={form}
          onClose={() => setAdding(false)}
          onCreated={(made) => {
            onChanged()
            navigate(accountHref(s.uid, made.uid))
          }}
        />
      )}
      <Stack gap={4}>
        {off && (
          <Note>
            <p>
              Login is off: nobody is asked anything, and every connection runs as{' '}
              {runner !== undefined ? (
                <InlineLink href={accountHref(s.uid, runner.uid)}>{runsAs}</InlineLink>
              ) : (
                <span className="font-mono">{runsAs || 'no account'}</span>
              )}
              . Choose another account, or switch the login on, in the {catalog.protocolTitle(proto)} settings (
              <InlineLink href={serverHref(s.uid, 'settings')}>Settings</InlineLink>).
            </p>
          </Note>
        )}
        {s.forcedBackend !== '' && (
          <Note>
            Emulation: {catalog.emulationTitle(s.forcedBackend)} for every session on this server, whatever each account says.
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
              <AccountRow key={a.id} account={a} server={s} runsAs={a.name === runsAs} />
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

/** One account: its name, how it signs in and its emulation; a link to its page. */
function AccountRow({ account: a, server: s, runsAs }: { account: Account; server: Server; runsAs: boolean }) {
  const catalog = useCatalog()
  const landing = s.forcedBackend !== '' ? `Emulation: ${catalog.emulationTitle(s.forcedBackend)} (this server's choice)` : a.landing(catalog)
  const href = accountHref(s.uid, a.uid)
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
        {runsAs && <Chip>every connection (login off)</Chip>}
        <SignInChip account={a} />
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
 * /servers/<uid>/accounts/<account-uid>: one account, its name in the trail
 * and as its card's title, renamed where it stands. Read from the server's
 * accounts, which the server's page holds for all its pages; once removed,
 * back to the list.
 */
export function AccountPage({
  server: s,
  id,
  accounts,
  error,
  onChanged,
}: {
  server: Server
  /** Its UID, as the path names it. */
  id: string
  accounts: Account[] | null
  error: string
  onChanged: () => void
}) {
  const catalog = useCatalog()
  const form = catalog.accountForm(s.view.proto)
  const a = accounts?.find((x) => x.is(id))
  useEffect(() => {
    if (a !== undefined) nameItem('accounts', id, a.name)
  }, [id, a])
  if (accounts === null) return error !== '' ? <ErrorBanner error={error} /> : <Loading />
  if (a === undefined || form === undefined) {
    return (
      <Card title="Account">
        <Muted>
          No such account on {s.name}: it may have been removed. <InlineLink href={serverHref(s.uid, 'accounts')}>All accounts</InlineLink>
        </Muted>
      </Card>
    )
  }
  const rename = async (name: string) => {
    try {
      await api.accounts.update(a.uid, { name })
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) throw new Error(`${s.name} already has an account named ${name}.`)
      throw err
    }
    onChanged()
  }
  return (
    <Card
      heading={<EditableTitle value={a.name} label={form.name.label} onSave={rename} size="card" />}
      aside={<SignInChip account={a} />}
    >
      <AccountEditor account={a} server={s} form={form} onChanged={onChanged} />
    </Card>
  )
}

/**
 * Everything about one account but its name (the card's title), each part
 * saved on its own, in the order of the protocol's account form: the
 * password, the SSH keys where the protocol takes keys, the emulation.
 */
function AccountEditor({
  account: a,
  server: s,
  form,
  onChanged,
}: {
  account: Account
  server: Server
  form: AccountFormInfo
  onChanged: () => void
}) {
  return (
    <Stack gap={6}>
      <Section title={form.password.label}>
        <PasswordPart account={a} form={form} onChanged={onChanged} />
      </Section>
      {form.keys != null && (
        <Section title={form.keys.label}>
          <KeysPart account={a} form={form} onChanged={onChanged} />
        </Section>
      )}
      <Section title="Emulation">
        <LandingPart account={a} server={s} onChanged={onChanged} />
      </Section>
      <RemovePart account={a} server={s} onChanged={onChanged} />
    </Stack>
  )
}

/**
 * The password: set, changed or removed. Without one, what that means on
 * this protocol is said plainly (the protocol's words).
 */
function PasswordPart({ account: a, form, onChanged }: { account: Account; form: AccountFormInfo; onChanged: () => void }) {
  const confirm = useConfirm()
  const [editing, setEditing] = useState(false)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const { pending, error, setError, run } = useAction()
  const label = form.password.label
  const lower = label.toLowerCase()
  useEffect(() => setEditing(false), [a.hasPassword])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password === '') return setError(`Type the new ${lower}.`)
    if (password !== repeat) return setError('The two passwords do not match.')
    const ok = await run('set', () => api.accounts.setPassword(a.uid, password))
    if (ok) {
      setPassword('')
      setRepeat('')
      setEditing(false)
      onChanged()
    }
  }
  const remove = () =>
    void confirm({
      title: `Remove the ${lower}?`,
      body: <p>{noPasswordMeans(form, a.keys.length)}</p>,
      confirmLabel: `Remove ${lower}`,
      tone: 'danger',
      action: async () => {
        await api.accounts.setPassword(a.uid, '')
        onChanged()
      },
    })

  return (
    <Stack gap={3}>
      {!editing && (
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex-1 basis-64 text-sm text-on-surface">
            {a.hasPassword ? `${label} set.` : noPasswordMeans(form, a.keys.length)}
          </span>
          <Button variant="tonal" onClick={() => setEditing(true)}>
            {a.hasPassword ? `Change ${lower}` : `Set ${lower}`}
          </Button>
          {a.hasPassword && (
            <Button variant="outlined" tone="error" onClick={remove}>
              Remove
            </Button>
          )}
        </div>
      )}
      {(form.password.help ?? '') !== '' && <Muted size="xs">{form.password.help}</Muted>}
      {editing && (
        <form onSubmit={(e) => void submit(e)}>
          <Stack gap={3}>
            <div className="flex flex-wrap gap-4">
              <Field label={`New ${lower}`} type="password" value={password} onChange={setPassword} autoComplete="new-password" autoFocus grow />
              <Field label={`Repeat ${lower}`} type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" grow />
            </div>
            <ErrorBanner error={error} />
            <Actions end>
              <Button variant="outlined" onClick={() => setEditing(false)} disabled={pending}>
                Cancel
              </Button>
              <Button type="submit" busy={pending}>
                {a.hasPassword ? `Change ${lower}` : `Set ${lower}`}
              </Button>
            </Actions>
          </Stack>
        </form>
      )}
    </Stack>
  )
}

/** The SSH public keys it signs in with: each removable, and one more pasted in. */
function KeysPart({ account: a, form, onChanged }: { account: Account; form: AccountFormInfo; onChanged: () => void }) {
  const confirm = useConfirm()
  const [line, setLine] = useState('')
  const { pending, error, setError, run } = useAction()
  const add = async (e: FormEvent) => {
    e.preventDefault()
    if (line.trim() === '') return setError('Paste a public key: one line of authorized_keys.')
    const ok = await run('add', () => api.accounts.addKey(a.uid, line.trim()))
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
          {a.keys.length === 1 && !a.hasPassword ? ` ${form.password.none}` : ''}
        </p>
      ),
      confirmLabel: 'Remove key',
      tone: 'danger',
      action: async () => {
        await api.accounts.removeKey(a.uid, k.id)
        onChanged()
      },
    })

  return (
    <Stack gap={3}>
      {(form.keys?.help ?? '') !== '' && <Muted size="xs">{form.keys?.help}</Muted>}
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

/**
 * Its emulation once signed in, read only, and "Emulation settings"
 * opening the dialog that changes it; saved there, for the next sign-in.
 */
function LandingPart({ account: a, server: s, onChanged }: { account: Account; server: Server; onChanged: () => void }) {
  const catalog = useCatalog()
  const [open, setOpen] = useState(false)
  const place = accountPlace(s, catalog)
  const draft = a.landingDraft(catalog)
  return (
    <Stack gap={3}>
      {s.forcedBackend !== '' && (
        <Muted>Kept with the account; this server&rsquo;s emulation, {catalog.emulationTitle(s.forcedBackend)}, applies to every session instead.</Muted>
      )}
      <EmulationSummary catalog={catalog} place={place} draft={draft} />
      <Actions>
        <Button variant="tonal" icon="advanced" onClick={() => setOpen(true)}>
          Emulation settings
        </Button>
      </Actions>
      {open && (
        <EmulationModal
          catalog={catalog}
          place={place}
          initial={draft}
          termNote={accountTermNote(s)}
          onClose={() => setOpen(false)}
          onSave={async (d) => {
            await api.accounts.update(a.uid, d.toWire())
            onChanged()
          }}
          saveNote="Applies to the next sign-in."
        />
      )}
    </Stack>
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
        await api.accounts.remove(a.uid)
        onChanged()
        navigate(serverHref(s.uid, 'accounts'))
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
