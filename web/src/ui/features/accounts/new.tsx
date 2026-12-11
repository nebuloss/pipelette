import { useState, type FormEvent } from 'react'
import { ApiError, api, messageOf, type AccountView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { NewAccountDraft } from '../../domain/account'
import { typeLabel } from '../../domain/catalog'
import { nameProblem } from '../../domain/server'
import { useAction } from '../../hooks'
import { Actions, Banner, Button, Checkbox, Field, Modal, Note, Overline, Stack, TextArea, tile } from '../../primitives'
import { LandingChoice, SignInChoice } from './parts'

/** What became of one copy: made, or why not. */
type CopyOutcome = { proto: string; error: string }

/**
 * Adding an account to one server type: its name, how it signs in, where it
 * lands, and the other types to create the same account on. Each copy is its
 * own account afterwards; one refused (the name taken there) does not undo
 * the others, and the dialog says which.
 */
export function NewAccount({
  proto,
  onClose,
  onCreated,
}: {
  proto: string
  onClose: () => void
  /** The account made on `proto`, once every copy has been tried; the dialog has closed. */
  onCreated: (made: AccountView) => void
}) {
  const catalog = useCatalog()
  const [draft, setDraft] = useState(() => NewAccountDraft.blank(proto))
  // Set once the account exists but some copy was refused: the dialog then
  // only reports, since creating again would be a duplicate.
  const [done, setDone] = useState<{ made: AccountView; failed: CopyOutcome[] } | null>(null)
  const { pending, error, setError, run } = useAction()
  const keys = catalog.acceptsKeys(proto)
  const others = catalog.accountTypes.filter((t) => t.name !== proto)
  const label = typeLabel(proto)
  const p = draft.plain
  const keyless = draft.copiesWithoutSignIn(catalog)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const problems = draft.errors(catalog, nameProblem(p.name, { required: true }))
    if (problems.length > 0) return setError(problems.join(' '))
    await run('create', async () => {
      const made = await create(proto)
      const failed: CopyOutcome[] = []
      for (const copy of draft.copies) {
        try {
          await create(copy)
        } catch (err) {
          // A lapsed session is the shell's to handle, not a copy's failure.
          if (err instanceof ApiError && err.isUnauthenticated) throw err
          failed.push({ proto: copy, error: messageOf(err) })
        }
      }
      if (failed.length === 0) finish(made)
      else setDone({ made, failed })
    })
  }

  /** One account, its refusal said in this dialog's words. */
  const create = async (on: string): Promise<AccountView> => {
    try {
      return await api.accounts.create(draft.toWire(catalog, on))
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        throw new Error(`${typeLabel(on)} already has an account named ${draft.plain.name.trim()}.`)
      }
      throw err
    }
  }

  const finish = (made: AccountView) => {
    onClose()
    onCreated(made)
  }

  if (done !== null) {
    const madeOn = [proto, ...draft.copies.filter((c) => !done.failed.some((f) => f.proto === c))]
    return (
      <Modal title="New account" onClose={() => finish(done.made)} size="lg">
        <Stack>
          <Banner tone="ok">
            {done.made.name} was created on {madeOn.map(typeLabel).join(', ')}.
          </Banner>
          <Banner tone="warn">
            <p className="m-0">Not every copy could be made:</p>
            <ul className="m-0 mt-1 list-disc pl-5">
              {done.failed.map((f) => (
                <li key={f.proto}>
                  {typeLabel(f.proto)}: {f.error}
                </li>
              ))}
            </ul>
          </Banner>
          <Actions end>
            <Button onClick={() => finish(done.made)}>Done</Button>
          </Actions>
        </Stack>
      </Modal>
    )
  }

  return (
    <Modal title={`New ${label} account`} onClose={onClose} size="lg">
      <form onSubmit={(e) => void submit(e)}>
        <Stack>
          <Field label="Name" value={p.name} onChange={(name) => setDraft(draft.with({ name }))} autoFocus />

          <div className="flex flex-col gap-2">
            <Overline>Signs in with</Overline>
            <SignInChoice proto={proto} keys={keys} open={p.open} onChange={(open) => setDraft(draft.with({ open }))} />
          </div>
          {!p.open && (
            <>
              <div className="flex flex-wrap gap-4">
                <Field
                  label={keys ? 'Password (optional with a key)' : 'Password'}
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
              {keys && (
                <TextArea
                  label="SSH public key (optional)"
                  value={p.key}
                  onChange={(key) => setDraft(draft.with({ key }))}
                  rows={2}
                  mono
                  placeholder="ssh-ed25519 AAAA… me@laptop"
                />
              )}
            </>
          )}

          <div className="flex flex-col gap-2">
            <Overline>Lands in</Overline>
            <LandingChoice
              catalog={catalog}
              value={draft.backend}
              onChange={(b) => setDraft(draft.withBackend(b, catalog))}
              options={draft.backendOptions}
              onOptionsChange={(m) => setDraft(draft.withBackendOptions(m))}
            />
            <p className="m-0 px-1 text-xs text-on-surface-variant">
              Where a session goes once signed in, unless the server it signs in to sets its own.
            </p>
          </div>

          {others.length > 0 && (
            <div className={`${tile} px-4 py-3`}>
              <div className="text-sm font-medium text-on-surface">Also create on</div>
              <div className="mt-1 flex flex-wrap gap-x-2">
                {others.map((t) => (
                  <Checkbox
                    key={t.name}
                    checked={draft.copies.includes(t.name)}
                    onChange={(on) => setDraft(draft.withCopy(t.name, on))}
                    label={t.typeLabel}
                    dense
                  />
                ))}
              </div>
              <p className="m-0 mt-1 text-xs leading-relaxed text-on-surface-variant">
                The same name, sign-in and landing on those server types too. Each copy is a separate account
                afterwards{keys ? '; SSH keys are not copied where they do not apply' : ''}.
              </p>
            </div>
          )}
          {keyless.length > 0 && (
            <Note tone="warn">
              Without a password, the {keyless.map(typeLabel).join(' and ')} cop{keyless.length === 1 ? 'y' : 'ies'} could
              not sign in: keys only work over SSH.
            </Note>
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
