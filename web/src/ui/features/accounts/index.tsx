import { useState, type FormEvent } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Account, DEFAULT_BACKEND } from '../../domain/account'
import { nameProblem } from '../../domain/server'
import { useAction, useLoader } from '../../hooks'
import { accountHref, navigate } from '../../route'
import {
  Actions,
  AddButton,
  Button,
  Card,
  Chip,
  Empty,
  ErrorBanner,
  Field,
  ListRow,
  ListSummary,
  ListToolbar,
  Loading,
  Modal,
  Page,
  Stack,
  Switch,
  TextArea,
  tile,
} from '../../primitives'
import { ExtensionSelect } from '../options'

/**
 * The accounts people log in as (claudication's clients list): each with how
 * it logs in and what it gets. Only pipelette knows them; none exists on the
 * host.
 */
export default function Accounts() {
  const [adding, setAdding] = useState(false)
  const { data, error, loading } = useLoader((signal) => api.accounts.list(signal))
  const accounts = (data ?? []).map((a) => new Account(a))

  return (
    <Page>
      <ListToolbar action={<AddButton onClick={() => setAdding(true)}>New account</AddButton>}>
        {accounts.length > 0 && (
          <ListSummary>
            {accounts.length} account{accounts.length === 1 ? '' : 's'}
          </ListSummary>
        )}
      </ListToolbar>

      {adding && <NewAccount onClose={() => setAdding(false)} />}

      <Card
        info={
          <>
            <p>
              An account logs in with a password, SSH keys, or as a guest, which takes any password. Open one to
              change how it logs in and what it gets once logged in.
            </p>
            <p>Changes apply to the next login; sessions already open go on.</p>
          </>
        }
      >
        <ErrorBanner error={error} className="mb-4" />
        {loading ? (
          <Loading />
        ) : accounts.length === 0 ? (
          <Empty>No accounts: nobody can log in where a server asks for one. Add one above.</Empty>
        ) : (
          <Stack gap={2} as="ul">
            {accounts.map((a) => (
              <li key={a.id}>
                <ListRow
                  href={accountHref(a.id)}
                  title={a.name}
                  subtitle={<>backend {a.backendLabel}</>}
                  chips={<MethodChips account={a} />}
                />
              </li>
            ))}
          </Stack>
        )}
      </Card>
    </Page>
  )
}

/** How an account logs in, as chips, and a warning when it cannot. */
export function MethodChips({ account: a }: { account: Account }) {
  return (
    <>
      {a.methods.map((m) => (
        <Chip key={m.label} tone={m.tone}>
          {m.label}
        </Chip>
      ))}
      {!a.canLogIn && <Chip tone="warn">cannot log in</Chip>}
    </>
  )
}

/**
 * Adding an account: its name, how it logs in, and its backend. The
 * backend's settings, and more keys, are on its page.
 */
function NewAccount({ onClose }: { onClose: () => void }) {
  const catalog = useCatalog()
  const [name, setName] = useState('')
  const [guest, setGuest] = useState(false)
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')
  const [key, setKey] = useState('')
  const [backend, setBackend] = useState('')
  const { pending, error, setError, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problem = nameProblem(name, { required: true })
    if (problem !== '') return setError(problem)
    if (!guest && password !== repeat) return setError('The two passwords do not match.')
    await run('create', async () => {
      const made = await api.accounts.create({
        name: name.trim(),
        guest,
        password: guest ? undefined : password === '' ? undefined : password,
        keys: key.trim() === '' ? undefined : [key.trim()],
        backend: backend === '' ? undefined : backend,
      })
      onClose()
      navigate(accountHref(made.id))
    })
  }

  return (
    <Modal title="New account" onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <Field label="Name" value={name} onChange={setName} autoFocus />
          <div className={`${tile} px-4 py-3`}>
            <Switch
              checked={guest}
              onChange={setGuest}
              label="Guest"
              info={<p>Logs in with any password, or none where the protocol allows it. A guest has no password.</p>}
            />
          </div>
          {!guest && (
            <>
              <Field label="Password" type="password" value={password} onChange={setPassword} autoComplete="new-password" />
              {password !== '' && (
                <Field label="Repeat password" type="password" value={repeat} onChange={setRepeat} autoComplete="new-password" />
              )}
            </>
          )}
          <TextArea
            label="SSH public key (optional)"
            value={key}
            onChange={setKey}
            rows={2}
            mono
            placeholder="ssh-ed25519 AAAA… me@laptop"
          />
          <ExtensionSelect
            label="Backend"
            value={backend}
            extensions={catalog.backends}
            onChange={setBackend}
            none={{ label: `Default (${DEFAULT_BACKEND})` }}
          />
          <ErrorBanner error={error} />
          <Actions end>
            <Button variant="outlined" onClick={onClose} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" busy={pending}>
              {pending ? 'Creating…' : 'Create account'}
            </Button>
          </Actions>
        </Stack>
      </form>
    </Modal>
  )
}
