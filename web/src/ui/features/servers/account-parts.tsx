import type { AccountFormInfo } from '../../../api/client'
import type { Account, SignInMethod } from '../../domain/account'
import { KIND, type Catalog } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { Chip, Muted, Overline } from '../../primitives'
import type { EmulationPlace } from '../emulation'

/** How an account signs in, as one chip: "password", "password or SSH key", "SSH key", "open: no password". */
export function SignInChip({ account: a }: { account: Account }) {
  const s = a.signIn
  return <Chip tone={s.tone}>{s.label}</Chip>
}

/**
 * What an account's name is on this server's protocol: its label, its rules
 * and an example, under the name field.
 */
export function NameHelp({ form }: { form: AccountFormInfo }) {
  const help = form.name.help ?? ''
  const example = form.name.example ?? ''
  if (help === '' && example === '') return null
  return (
    <Muted size="xs">
      {help}
      {example !== '' ? `${help !== '' ? ' ' : ''}For example ${example}.` : ''}
    </Muted>
  )
}

/**
 * How it signs in, one way at a time, the ways side by side: a password, an
 * SSH key (where the server's type takes keys), or open (no password: anyone
 * who knows the name). What the chosen one means is said under it.
 */
export function SignInChoice({
  form,
  value,
  onChange,
  disabled,
}: {
  /** The protocol's account form: "SSH key" is offered where it takes keys. */
  form: AccountFormInfo
  value: SignInMethod
  onChange: (m: SignInMethod) => void
  disabled?: boolean
}) {
  const ways: { id: SignInMethod; label: string; means: string }[] = [
    { id: 'password', label: 'Password', means: `Signs in with its own ${form.password.label.toLowerCase()}.` },
    ...(form.keys != null || value === 'key'
      ? [{ id: 'key' as const, label: 'SSH key', means: 'Signs in with one of its public keys; no password.' }]
      : []),
    { id: 'open', label: 'Open', means: 'No password: anyone who knows the name signs in.' },
  ]
  return (
    <div className="flex flex-col gap-2">
      <Overline>Signs in with</Overline>
      <div
        role="radiogroup"
        aria-label="Signs in with"
        className="inline-flex w-fit overflow-hidden rounded-md3-full border border-outline"
      >
        {ways.map((w, i) => {
          const on = w.id === value
          return (
            <button
              key={w.id}
              type="button"
              role="radio"
              aria-checked={on}
              disabled={disabled}
              onClick={() => onChange(w.id)}
              className={`state-layer flex h-10 items-center gap-2 px-4 text-sm font-medium ${i > 0 ? 'border-l border-outline' : ''} ${
                on ? 'bg-secondary-container text-on-secondary-container' : 'text-on-surface'
              }`}
            >
              {on && (
                <svg viewBox="0 0 24 24" aria-hidden className="size-4 fill-current">
                  <path d="M9 16.17 4.83 12l-1.42 1.41L9 19 21 7l-1.41-1.41z" />
                </svg>
              )}
              {w.label}
            </button>
          )
        })}
      </div>
      <p className="m-0 px-1 text-xs text-on-surface-variant">{ways.find((w) => w.id === value)?.means}</p>
    </div>
  )
}

/**
 * An account's place: '' is the default backend, its '' terminal type the
 * server's; an account never forces one.
 */
export function accountPlace(server: Server, catalog: Catalog): EmulationPlace {
  return {
    proto: server.view.proto,
    none: {
      label: `Default (${catalog.emulationTitle('').toLowerCase()})`,
      hint: 'what a session that names nothing else gets',
    },
    termNone: {
      label: `The server's (${server.view.term})`,
      hint: 'the server\'s, unless the client says it is another',
      value: server.view.term,
    },
    termChoice: {
      none: "The server's",
      noneHint: 'Whatever the server gives its sessions.',
      some: 'A specific type',
      someHint:
        catalog.extension(KIND.protocol, server.view.proto)?.reportsTerm === false
          ? "This account's sessions get the type chosen here."
          : "For this account's sessions whose client does not say which terminal it is.",
    },
    charset: {
      none: {
        label: `The server's (${catalog.charsetName(server.view.charset ?? '')})`,
        hint: "the character set the server sends; another one here for this account's sessions",
      },
    },
  }
}

/** Under an account's terminal type: that the server's is forced, when it is. */
export function accountTermNote(server: Server): string | undefined {
  return server.view.term_force === true ? `This server forces ${server.view.term} for every session.` : undefined
}
