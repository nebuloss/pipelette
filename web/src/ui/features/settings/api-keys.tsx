import { useState, type FormEvent } from 'react'
import { api, type ApiToken, type NewApiToken, type TokenScope } from '../../../api/client'
import { ago, dateTime } from '../../format'
import { useAction, useLoader } from '../../hooks'
import {
  Actions,
  AddButton,
  AppLink,
  Button,
  Card,
  Chip,
  ChoiceCards,
  CopyButton,
  Empty,
  ErrorBanner,
  ErrorState,
  Field,
  IconButton,
  Loading,
  Modal,
  Note,
  Stack,
  Tip,
  tile,
  useConfirm,
} from '../../primitives'
import { trafficHref } from '../../route'
import { tokenCallsHref } from '../traffic/api-calls'

/** The two scopes, as the create form offers them and the list names them. */
const SCOPES: { id: TokenScope; title: string; description: string }[] = [
  { id: 'read', title: 'Read', description: 'GET only: reads everything this UI shows, changes nothing.' },
  {
    id: 'full',
    title: 'Full',
    description: 'Everything this UI does (servers, accounts, Settings), except managing API keys.',
  },
]

const scopeTitle = (s: TokenScope) => SCOPES.find((x) => x.id === s)?.title ?? s

/** A token's name: 1 to 64 letters, digits, dots, dashes or underscores, as the server checks it. */
const NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/

/** The example the page and the secret's dialog give, against this very pipelette. */
const example = (secret: string) => `curl -H "Authorization: Bearer ${secret}" ${window.location.origin}/api/listeners`

/**
 * Settings → API keys, as ozone's API tokens: for agents and scripts, which
 * call the admin API with a token instead of signing in. Made with a name
 * and a scope; its secret shown once; listed by its prefix, when it was
 * made and last used; revoked. Each token's calls are in Monitor → API calls.
 */
export function ApiKeys() {
  const { data, error, loading, reload } = useLoader((signal) => api.tokens.list(signal))
  const [adding, setAdding] = useState(false)
  const [made, setMade] = useState<NewApiToken | null>(null)

  return (
    <Card
      title="API keys"
      aside={<AddButton onClick={() => setAdding(true)}>New key</AddButton>}
      info={
        <>
          <p>
            For agents and scripts: they call this pipelette's admin API (every <code>/api/</code> endpoint this UI uses)
            with <code>Authorization: Bearer &lt;secret&gt;</code>, without the password.
          </p>
          <p>
            An agent finds everything by itself: the API is described at{' '}
            <a className="underline" href="/api/openapi.json" target="_blank" rel="noreferrer">
              /api/openapi.json
            </a>{' '}
            (OpenAPI 3.1), with a short guide at{' '}
            <a className="underline" href="/llms.txt" target="_blank" rel="noreferrer">
              /llms.txt
            </a>
            ; both open without signing in.
          </p>
          <p>
            A <b>read</b> key makes GET calls only; a <b>full</b> key does everything, except managing keys: that takes
            someone signed in here.
          </p>
          <p>
            Every call a key makes is logged in <AppLink href={trafficHref('api')}>Monitor → API calls</AppLink>.
          </p>
        </>
      }
    >
      <Stack gap={4}>
        <div className={`${tile} flex items-start gap-2 px-3 py-2`}>
          <code className="min-w-0 flex-1 font-mono text-xs break-all text-on-surface-variant">{example('plt_…')}</code>
          <CopyButton value={example('plt_…')} />
        </div>
        {loading && data === null ? (
          <Loading />
        ) : data === null ? (
          <ErrorState message={error} onRetry={() => void reload()} />
        ) : data.length === 0 ? (
          <Empty>No API keys yet.</Empty>
        ) : (
          <Stack gap={2} as="ul">
            {data.map((t) => (
              <TokenRow key={t.id} token={t} onRevoked={() => void reload()} />
            ))}
          </Stack>
        )}
      </Stack>
      {adding && (
        <NewKey
          taken={(data ?? []).map((t) => t.name)}
          onClose={() => setAdding(false)}
          onMade={(t) => {
            setAdding(false)
            setMade(t)
            void reload()
          }}
        />
      )}
      {made !== null && <Secret token={made} onClose={() => setMade(null)} />}
    </Card>
  )
}

function TokenRow({ token: t, onRevoked }: { token: ApiToken; onRevoked: () => void }) {
  const confirm = useConfirm()
  const revoke = async () => {
    const ok = await confirm({
      title: `Revoke ${t.name}?`,
      body: (
        <p className="m-0">
          Whatever uses it is refused from now on. This cannot be undone: a new key has a new secret.
        </p>
      ),
      confirmLabel: 'Revoke',
      tone: 'danger',
      action: () => api.tokens.revoke(t.id),
    })
    if (ok) onRevoked()
  }
  return (
    <li className={`${tile} flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3`}>
      <div className="min-w-0 flex-1 basis-56">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono text-sm font-medium text-on-surface">{t.name}</span>
          <Chip tone={t.scope === 'full' ? 'warn' : 'neutral'}>{scopeTitle(t.scope)}</Chip>
        </div>
        <div className="text-xs text-on-surface-variant tabular-nums">
          <code className="font-mono">{t.prefix}…</code> ·{' '}
          <Tip tip={dateTime(t.created)}>
            <span>made {ago(t.created)}</span>
          </Tip>{' '}
          ·{' '}
          {t.last_used !== undefined && t.last_used !== '' ? (
            <Tip tip={dateTime(t.last_used)}>
              <span>used {ago(t.last_used)}</span>
            </Tip>
          ) : (
            'never used'
          )}
        </div>
      </div>
      <AppLink href={tokenCallsHref(t.name)}>Its calls</AppLink>
      <IconButton label={`Revoke ${t.name}`} tone="error" onClick={() => void revoke()}>
        <path d="M6 19c0 1.1.9 2 2 2h8c1.1 0 2-.9 2-2V7H6v12zM19 4h-3.5l-1-1h-5l-1 1H5v2h14V4z" />
      </IconButton>
    </li>
  )
}

/** The form a key is made with: its name and its scope. Its secret is shown next. */
function NewKey({ taken, onClose, onMade }: { taken: string[]; onClose: () => void; onMade: (t: NewApiToken) => void }) {
  const [name, setName] = useState('')
  const [scope, setScope] = useState<TokenScope>('read')
  const { pending, error, setError, run } = useAction()
  const trimmed = name.trim()
  const problem =
    trimmed === ''
      ? ''
      : !NAME.test(trimmed)
        ? 'A name is 1 to 64 letters, digits, dots, dashes or underscores, starting with a letter or a digit.'
        : taken.includes(trimmed)
          ? 'A key already has this name.'
          : ''

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (trimmed === '' || problem !== '') {
      setError(problem || 'Name it: who or what uses it.')
      return
    }
    let made: NewApiToken | null = null
    const ok = await run('create', async () => {
      made = await api.tokens.create(trimmed, scope)
    })
    if (ok && made !== null) onMade(made)
  }

  return (
    <Modal title="New API key" onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <div>
            <Field label="Name" value={name} onChange={setName} autoFocus mono />
            <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
              Who or what uses it, e.g. deploy-bot. Letters, digits, dots, dashes, underscores.
            </p>
          </div>
          {problem !== '' && <Note tone="error">{problem}</Note>}
          <ChoiceCards<TokenScope> label="Scope" value={scope} onChange={setScope} options={SCOPES} />
          <ErrorBanner error={error} />
          <Actions end>
            <Button variant="text" onClick={onClose} disabled={pending}>
              Cancel
            </Button>
            <Button type="submit" busy={pending} disabled={trimmed === '' || problem !== ''}>
              Create
            </Button>
          </Actions>
        </Stack>
      </form>
    </Modal>
  )
}

/** The secret, this once, with a copy button and the example filled in. */
function Secret({ token, onClose }: { token: NewApiToken; onClose: () => void }) {
  return (
    <Modal title={`Key ${token.name} created`} onClose={onClose} size="lg">
      <Stack gap={4}>
        <Note tone="warn">Copy the secret now: it is shown only this once. Lost, revoke the key and make another.</Note>
        <div className="flex items-center gap-2 rounded-md3-m bg-surface-highest px-3 py-2">
          <code className="min-w-0 flex-1 font-mono text-sm break-all text-on-surface select-all">{token.secret}</code>
          <CopyButton value={token.secret} />
        </div>
        <div>
          <p className="mt-0 mb-2 text-sm text-on-surface">For example, the servers:</p>
          <div className="flex items-start gap-2 rounded-md3-m bg-surface-lowest px-3 py-2">
            <code className="min-w-0 flex-1 font-mono text-xs break-all text-on-surface-variant select-all">{example(token.secret)}</code>
            <CopyButton value={example(token.secret)} />
          </div>
        </div>
        <Actions end>
          <Button onClick={onClose}>Done</Button>
        </Actions>
      </Stack>
    </Modal>
  )
}
