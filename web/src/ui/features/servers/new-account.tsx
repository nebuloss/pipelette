import { useState, type FormEvent } from 'react'
import { ApiError, api, type AccountView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { NewAccountDraft, accountName } from '../../domain/account'
import { nameProblem, type Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { Actions, Banner, Button, Field, Modal, Muted, Stack, TextArea } from '../../primitives'
import { EmulationSections } from '../emulation'
import { OptionsForm } from '../options'
import { SignInChoice, accountPlace, accountTermNote } from './account-parts'

/**
 * Adding an account to one server: its name, how it signs in (a password,
 * an SSH key where the server's type takes keys, or open access: one of
 * them), its protocol's attributes if it has any (NS/VT: an MPE user's home
 * group and account password), and its emulation. The name is the server's
 * own: another server may have the same.
 */
export function NewAccount({
  server: s,
  onClose,
  onCreated,
}: {
  server: Server
  onClose: () => void
  /** Once created; the dialog has closed. */
  onCreated: (made: AccountView) => void
}) {
  const catalog = useCatalog()
  const proto = s.view.proto
  const keys = catalog.acceptsKeys(proto)
  const spec = catalog.accountSpec(proto)
  const name = accountName(spec)
  const [draft, setDraft] = useState(() => NewAccountDraft.blank(keys, catalog, spec))
  const { pending, error, setError, run } = useAction()
  const p = draft.plain

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors(nameProblem(p.name, { required: true }))
    if (problems.length > 0) return setError(problems.join(' '))
    await run('create', async () => {
      try {
        const made = await api.accounts.create(s.uid, draft.toWire())
        onClose()
        onCreated(made)
      } catch (err) {
        if (err instanceof ApiError && err.status === 409) {
          throw new Error(`${s.name} already has an account named ${p.name.trim()}.`)
        }
        throw err
      }
    })
  }

  return (
    <Modal title={`New account on ${s.name}`} onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <div>
            <Field label={name.label} value={p.name} onChange={(n) => setDraft(draft.with({ name: n }))} autoFocus />
            {name.help !== '' && (
              <Muted size="xs">
                {name.help}
                {name.example !== '' ? ` For example ${name.example}.` : ''}
              </Muted>
            )}
          </div>

          <SignInChoice proto={proto} keys={keys} value={p.method} onChange={(method) => setDraft(draft.with({ method }))} />
          {p.method === 'password' && (
            <div className="flex flex-wrap gap-4">
                <Field
                  label="Password"
                  type="password"
                  value={p.password}
                  onChange={(password) => setDraft(draft.with({ password }))}
                  autoComplete="new-password"
                  grow
                />
                <Field
                  label="Repeat password"
                  type="password"
                  value={p.repeat}
                  onChange={(repeat) => setDraft(draft.with({ repeat }))}
                  autoComplete="new-password"
                  grow
                />
            </div>
          )}
          {p.method === 'key' && (
            <TextArea
              label="SSH public key"
              value={p.key}
              onChange={(key) => setDraft(draft.with({ key }))}
              rows={2}
              mono
              placeholder="ssh-ed25519 AAAA… me@laptop"
            />
          )}
          {p.method === 'open' && <Muted>No password: anyone may sign in as {p.name.trim() || 'this name'}.</Muted>}

          {!draft.attrs.empty && (
            <OptionsForm model={draft.attrs} onChange={(attrs) => setDraft(draft.withAttrs(attrs))} />
          )}

          <EmulationSections
            catalog={catalog}
            place={accountPlace(s, catalog)}
            draft={draft.landing}
            onChange={(l) => setDraft(draft.withLanding(l))}
            termNote={accountTermNote(s)}
          />
          {s.forcedBackend !== '' && (
            <Muted size="xs">Kept with the account, but this server gives every session its own emulation.</Muted>
          )}

          {error !== '' && <Banner tone="error">{error}</Banner>}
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
