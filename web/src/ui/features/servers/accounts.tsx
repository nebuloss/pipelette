import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api, type AccountFormInfo } from '../../../api/client'
import { useCatalog } from '../../catalog'
import type { Account, SignInMethod, SshKey } from '../../domain/account'
import type { Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { nameItem } from '../../names'
import { accountHref, navigate, serverDialogHref, serverHref } from '../../route'
import {
  Actions,
  AddButton,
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
import { SignInChip, SignInChoice, accountPlace, accountTermNote } from './account-parts'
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

  if (form === undefined) return <UnusedAccounts server={s} accounts={accounts} error={error} onChanged={onChanged} />
  const off = s.loginOff(catalog)
  const runsAs = off ? s.runsAs : ''
  const list = accounts ?? []
  const runner = list.find((a) => a.name === runsAs)
  // A server whose settings let anyone through (a proxy's "Anyone").
  const unused = s.unusedAccounts(catalog)
  return (
    <Card
      title="Accounts"
      aside={<AddButton onClick={() => setAdding(true)}>New account</AddButton>}
      info={
        <>
          <p>Who signs in on this server. They are its own: removing the server removes them.</p>
          <p>Each account signs in one way: with a password{form.keys != null ? ', with an SSH key' : ''}, or open: no password, anyone who knows the name logs on.</p>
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
              . Choose another account, or switch the login on, in the{' '}
              <InlineLink href={serverDialogHref(s.uid, 'protocol')}>{catalog.protocolTitle(proto)} settings</InlineLink> (the
              server&rsquo;s Overview).
            </p>
          </Note>
        )}
        {unused !== null && (
          <Note>
            <p>
              Nobody is asked to sign in: {unused.map((u) => `${u.label} is “${u.now}”`).join(', ')}. These accounts go unused
              until {unused.map((u) => `${u.label} is “${u.use.join('” or “')}”`).join(', ')}, in{' '}
              <InlineLink href={serverDialogHref(s.uid, 'protocol')}>{catalog.protocolTitle(proto)} settings</InlineLink>.
            </p>
          </Note>
        )}
        {s.forcedBackend !== '' && (
          <Note>
            Application: {catalog.emulationTitle(s.forcedBackend)} for every session on this server, whatever each account says.
          </Note>
        )}
        {list.some((a) => a.problem !== '') && (
          <Note tone="warn">
            {list.filter((a) => a.problem !== '').length === 1 ? 'One account was' : 'Some accounts were'} made for
            another protocol and {list.filter((a) => a.problem !== '').length === 1 ? 'does' : 'do'} not fit{' '}
            {catalog.protocolTitle(proto)}: kept, but unable to sign in until fixed or removed (each one&rsquo;s page says why).
          </Note>
        )}
        <ErrorBanner error={error} />
        {accounts === null ? (
          error === '' && <Loading />
        ) : list.length === 0 ? (
          <Muted>
            {unused !== null ? 'No accounts yet.' : 'No accounts yet: nobody can sign in until one is added (New account).'}
          </Muted>
        ) : (
          <Stack gap={2} as="ul">
            {list.map((a) => (
              <AccountRow key={a.id} account={a} server={s} runsAs={a.name === runsAs} />
            ))}
          </Stack>
        )}
      </Stack>
    </Card>
  )
}

/** One account: its name, how it signs in and its emulation; a link to its page. */
function AccountRow({ account: a, server: s, runsAs }: { account: Account; server: Server; runsAs: boolean }) {
  const catalog = useCatalog()
  // Where its connections run no application (FTP, a proxy), nothing to say of one.
  const landing = !s.runsSessions(catalog)
    ? ''
    : s.forcedBackend !== ''
      ? `Application: ${catalog.emulationTitle(s.forcedBackend)} (this server's choice)`
      : a.landing(catalog)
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
          {landing !== '' && <span className="block truncate text-xs text-on-surface-variant">{landing}</span>}
        </span>
        {runsAs && <Chip>every connection (login off)</Chip>}
        {a.problem !== '' && <Chip tone="warn">cannot sign in</Chip>}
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
 * The Accounts page of a server whose protocol has no accounts: nothing
 * to say but that, unless it has accounts kept from the protocol it had
 * before (it changed): those are listed, unused, each to remove, and come
 * back into use if the server takes a protocol with accounts again.
 */
function UnusedAccounts({
  server: s,
  accounts,
  error,
  onChanged,
}: {
  server: Server
  accounts: Account[] | null
  error: string
  onChanged: () => void
}) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const list = accounts ?? []
  const title = catalog.protocolTitle(s.view.proto)
  if (list.length === 0) {
    return (
      <Card title="Accounts">
        <ErrorBanner error={error} />
        <Muted>{title} servers have no accounts: anyone who connects is served.</Muted>
      </Card>
    )
  }
  const remove = (a: Account) =>
    void confirm({
      title: `Remove ${a.name}?`,
      body: <p>It is forgotten: it would sign in again only if this server took a protocol with accounts.</p>,
      confirmLabel: 'Remove account',
      tone: 'danger',
      action: async () => {
        try {
          await api.accounts.remove(a.uid)
        } finally {
          onChanged()
        }
      },
    })
  return (
    <Card title="Accounts">
      <Stack gap={4}>
        <Note>
          {title} servers have no accounts: anyone who connects is served. These were made under the protocol it had
          before; they are kept, unused, and sign in again if it takes a protocol with accounts.
        </Note>
        <ErrorBanner error={error} />
        <Stack gap={2} as="ul">
          {list.map((a) => (
            <li key={a.id} className={`${tile} flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3`}>
              <span className="min-w-0 flex-1 basis-48 truncate font-medium text-on-surface">{a.name}</span>
              <Chip>unused</Chip>
              <Button variant="text" size="sm" tone="error" onClick={() => remove(a)}>
                Remove
              </Button>
            </li>
          ))}
        </Stack>
      </Stack>
    </Card>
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
    // How it signs in is the first thing in the card, as the choice: no
    // chip beside the name saying it again.
    <Card heading={<EditableTitle value={a.name} label={form.name.label} onSave={rename} size="card" />}>
      {a.problem !== '' && (
        <div className="mb-4">
          <Note tone="warn">
            It cannot sign in on this {catalog.protocolTitle(s.view.proto)} server: {a.problem}. It was made for another
            protocol and is kept: fix it here, or remove it.
          </Note>
        </div>
      )}
      {/* Keyed: what was typed for one account (a password, a key) does not
          stay on screen for the next one opened. */}
      <AccountEditor key={a.uid} account={a} server={s} form={form} onChanged={onChanged} />
    </Card>
  )
}

/** Everything about one account but its name (the card's title), each part saved on its own. */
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
  const catalog = useCatalog()
  return (
    <Stack gap={6}>
      {/* The choice carries its own label, "Signs in with". */}
      <SignInPart account={a} form={form} onChanged={onChanged} />
      {/* Only where its sessions run one: not on FTP or a proxy. */}
      {s.runsSessions(catalog) && (
        <Section title="Application">
          <LandingPart account={a} server={s} onChanged={onChanged} />
        </Section>
      )}
      <RemovePart account={a} server={s} form={form} onChanged={onChanged} />
    </Stack>
  )
}

/** "its password", "its 2 SSH keys", "its password and its SSH key": what open removes. */
function whatOpenRemoves(a: Account, form: AccountFormInfo): string {
  const parts: string[] = []
  if (a.hasPassword) parts.push(`its ${form.password.label.toLowerCase()}`)
  const n = a.keys.length
  if (n > 0) parts.push(n === 1 ? 'its SSH key' : `its ${n} SSH keys`)
  return parts.join(' and ')
}

/**
 * How it signs in, one way at a time: the list, then the chosen way's own
 * form. Choosing only shows the form; saving it (a password set, a key
 * added, open confirmed) makes it the account's one way in, and the others
 * are removed: after the new way is saved, so the account is never open in
 * between.
 */
function SignInPart({ account: a, form, onChanged }: { account: Account; form: AccountFormInfo; onChanged: () => void }) {
  const confirm = useConfirm()
  const [method, setMethod] = useState<SignInMethod>(a.method)
  useEffect(() => setMethod(a.method), [a.method])

  const dropKeys = async () => {
    for (const k of a.keys) await api.accounts.removeKey(a.uid, k.id)
  }
  const removed = whatOpenRemoves(a, form)
  const makeOpen = () =>
    void confirm({
      title: `Make ${a.name} open?`,
      body: (
        <>
          <p>Anyone who knows the name then signs in as {a.name}, with no password.</p>
          {removed !== '' && (
            <p>
              This removes {removed}; {a.keys.length > 0 ? 'they are' : 'it is'} not kept.
            </p>
          )}
          <p>{form.password.none}</p>
        </>
      ),
      confirmLabel: 'Make it open',
      tone: removed !== '' ? 'danger' : undefined,
      action: async () => {
        try {
          if (a.hasPassword) await api.accounts.setPassword(a.uid, '')
          await dropKeys()
        } finally {
          // Also after a failure part way: the page says what is stored.
          onChanged()
        }
      },
    })

  const keysGo = a.keys.length === 1 ? 'its SSH key is removed' : `its ${a.keys.length} SSH keys are removed`
  return (
    <Stack gap={4}>
      <SignInChoice form={form} value={method} onChange={setMethod} />
      {method === 'password' && (
        <PasswordForm account={a} form={form} onChanged={onChanged} after={dropKeys} />
      )}
      {method === 'password' && a.keys.length > 0 && (
        <Muted>
          {a.hasPassword
            ? `It has SSH keys too, which also sign it in; once the ${form.password.label.toLowerCase()} is changed, ${keysGo}: one way in at a time.`
            : `Once a ${form.password.label.toLowerCase()} is set, ${keysGo}: one way in at a time.`}
        </Muted>
      )}
      {method === 'key' && (
        <KeysPart
          account={a}
          onChanged={onChanged}
          after={async () => {
            if (a.hasPassword) await api.accounts.setPassword(a.uid, '')
          }}
        />
      )}
      {method === 'key' && a.hasPassword && (
        <Muted>Once a key is added, its {form.password.label.toLowerCase()} is removed: one way in at a time.</Muted>
      )}
      {method === 'open' &&
        (a.open ? (
          <Muted>{form.password.none}</Muted>
        ) : (
          <Actions>
            <Button variant="tonal" onClick={makeOpen}>
              Make it open
            </Button>
            <Muted>Until then it signs in as before.</Muted>
          </Actions>
        ))}
      {method !== a.method && method !== 'open' && <Muted>Until you save it, {a.name} signs in as before.</Muted>}
    </Stack>
  )
}

/** Setting, changing or removing the password, in the protocol's words ("User password"). */
function PasswordForm({
  account: a,
  form,
  onChanged,
  after,
}: {
  account: Account
  form: AccountFormInfo
  onChanged: () => void
  /** Run once the password is set: what makes it the one way in. */
  after: () => Promise<void>
}) {
  const confirm = useConfirm()
  const [editing, setEditing] = useState(!a.hasPassword)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const { pending, error, setError, run } = useAction()
  const label = form.password.label
  const lower = label.toLowerCase()
  useEffect(() => setEditing(!a.hasPassword), [a.hasPassword])

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password === '') return setError(`Type the new ${lower}.`)
    if (password !== repeat) return setError('The two passwords do not match.')
    const ok = await run('set', async () => {
      await api.accounts.setPassword(a.uid, password)
      await after()
    })
    if (ok) {
      setPassword('')
      setRepeat('')
      setEditing(false)
    }
    // Read again either way: the password may be set and a key's removal
    // the part that failed, and the page should say what is stored.
    onChanged()
  }
  const remove = () =>
    void confirm({
      title: `Remove the ${lower}?`,
      body:
        a.keys.length > 0 ? (
          <p>{a.name} then signs in only with its SSH keys.</p>
        ) : (
          <>
            <p>{a.name} is then open: anyone who knows the name signs in, with no password.</p>
            <p>{form.password.none}</p>
          </>
        ),
      confirmLabel: `Remove ${lower}`,
      tone: 'danger',
      action: async () => {
        await api.accounts.setPassword(a.uid, '')
        onChanged()
      },
    })

  const help = (form.password.help ?? '') !== '' && <Muted size="xs">{form.password.help}</Muted>
  if (!editing) {
    return (
      <Stack gap={2}>
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex-1 text-sm text-on-surface">{label} set.</span>
          <Button variant="tonal" onClick={() => setEditing(true)}>
            Change {lower}
          </Button>
          <Button variant="outlined" tone="error" onClick={remove}>
            Remove
          </Button>
        </div>
        {help}
      </Stack>
    )
  }
  return (
    <form onSubmit={(e) => void submit(e)}>
      <Stack gap={3}>
        {!a.hasPassword && <Muted>No {lower} yet: it does not sign in with one.</Muted>}
        <div className="flex flex-wrap gap-4">
          <Field label={`New ${lower}`} type="password" value={password} onChange={setPassword} autoComplete="new-password" grow />
          <Field label={`Repeat ${lower}`} type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" grow />
        </div>
        {help}
        <ErrorBanner error={error} />
        <Actions end>
          {a.hasPassword && (
            <Button variant="outlined" onClick={() => setEditing(false)} disabled={pending}>
              Cancel
            </Button>
          )}
          <Button type="submit" busy={pending}>
            {a.hasPassword ? `Change ${lower}` : `Set ${lower}`}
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
  after,
}: {
  account: Account
  onChanged: () => void
  /** Run once a key is added: what makes keys the one way in. */
  after: () => Promise<void>
}) {
  const confirm = useConfirm()
  const [line, setLine] = useState('')
  const { pending, error, setError, run } = useAction()
  const add = async (e: FormEvent) => {
    e.preventDefault()
    if (line.trim() === '') return setError('Paste a public key: one line of authorized_keys.')
    const ok = await run('add', async () => {
      await api.accounts.addKey(a.uid, line.trim())
      await after()
    })
    if (ok) setLine('')
    // Read again either way: the key may be added and the password's
    // removal the part that failed.
    onChanged()
  }
  const remove = (k: SshKey) =>
    void confirm({
      title: 'Remove this key?',
      body: (
        <>
          <p>
            {k.shortType} {k.comment !== '' ? `“${k.comment}”` : k.excerpt} no longer signs in as {a.name}.
          </p>
          {a.keys.length === 1 && !a.hasPassword && (
            <p>It is its last key: {a.name} is then open, anyone who knows the name signs in with no password.</p>
          )}
        </>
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
 * Its application once signed in, read only, and "Application settings"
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
        <Muted>Kept with the account; this server&rsquo;s application, {catalog.emulationTitle(s.forcedBackend)}, applies to every session instead.</Muted>
      )}
      <EmulationSummary catalog={catalog} place={place} draft={draft} />
      <Actions>
        <Button variant="tonal" icon="advanced" onClick={() => setOpen(true)}>
          Application settings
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

function RemovePart({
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
  const confirm = useConfirm()
  const gone = whatOpenRemoves(a, form)
  const remove = () =>
    void confirm({
      title: `Remove ${a.name}?`,
      body: (
        <p>
          It can no longer sign in to {s.name}
          {gone !== '' ? `, and ${gone} ${(a.hasPassword ? 1 : 0) + a.keys.length > 1 ? 'are' : 'is'} forgotten` : ''}. Sessions
          already open go on.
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
