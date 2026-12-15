import { useState, type FormEvent } from 'react'
import { ApiError, api, type AccountFormInfo, type AccountView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { NewAccountDraft } from '../../domain/account'
import { nameProblem, type Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { Actions, Banner, Button, Field, Modal, Muted, Stack, TextArea } from '../../primitives'
import { EmulationSections } from '../emulation'
import { NameHelp, accountPlace, accountTermNote, noPasswordMeans } from './account-parts'

/**
 * Adding an account to one server, as its protocol describes its accounts
 * (the catalog's account form): the name, an optional password, an optional
 * SSH key where the protocol takes keys, then the emulation. The name is the
 * server's own: another server may have the same.
 */
export function NewAccount({
  server: s,
  form,
  onClose,
  onCreated,
}: {
  server: Server
  form: AccountFormInfo
  onClose: () => void
  /** Once created; the dialog has closed. */
  onCreated: (made: AccountView) => void
}) {
  const catalog = useCatalog()
  const keys = form.keys != null
  const [draft, setDraft] = useState(() => NewAccountDraft.blank(keys, catalog))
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
            <Field label={form.name.label} value={p.name} onChange={(name) => setDraft(draft.with({ name }))} autoFocus />
            <NameHelp form={form} />
          </div>

          <div>
            <div className="flex flex-wrap gap-4">
              <Field
                label={`${form.password.label} (optional)`}
                type="password"
                value={p.password}
                onChange={(password) => setDraft(draft.with({ password }))}
                autoComplete="new-password"
                grow
              />
              <Field
                label={`Repeat ${form.password.label.toLowerCase()}`}
                type="password"
                value={p.repeat}
                onChange={(repeat) => setDraft(draft.with({ repeat }))}
                autoComplete="new-password"
                grow
              />
            </div>
            <Muted size="xs">
              {p.password === '' ? noPasswordMeans(form, draft.key === '' ? 0 : 1) : (form.password.help ?? '')}
            </Muted>
          </div>

          {form.keys != null && (
            <div>
              <TextArea
                label={`${form.keys.label} (optional)`}
                value={p.key}
                onChange={(key) => setDraft(draft.with({ key }))}
                rows={2}
                mono
                placeholder="ssh-ed25519 AAAA… me@laptop"
              />
              {(form.keys.help ?? '') !== '' && <Muted size="xs">{form.keys.help}</Muted>}
            </div>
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
