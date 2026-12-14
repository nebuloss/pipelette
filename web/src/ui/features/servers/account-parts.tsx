import type { Account, LandingDraft, SignInMethod } from '../../domain/account'
import { DEFAULT_BACKEND, OFF_HINT, landingTitle, openAccessPhrase, type Catalog } from '../../domain/catalog'
import { Chip, Overline, Select, type SelectOption } from '../../primitives'
import { OptionsForm } from '../options'

/** How an account signs in on a server of `proto`, as one chip: amber when it cannot. */
export function SignInChip({ account: a, proto }: { account: Account; proto: string }) {
  const s = a.signIn(proto)
  return <Chip tone={s.tone}>{s.label}</Chip>
}

/**
 * How it signs in, one way at a time, the ways side by side: a password, an
 * SSH key (where the server's type takes keys), or open access. What the
 * chosen one means on this server type is said under it.
 */
export function SignInChoice({
  proto,
  keys,
  value,
  onChange,
  disabled,
}: {
  proto: string
  /** The type takes SSH keys: "SSH key" is offered. */
  keys: boolean
  value: SignInMethod
  onChange: (m: SignInMethod) => void
  disabled?: boolean
}) {
  const ways: { id: SignInMethod; label: string; means: string }[] = [
    { id: 'password', label: 'Password', means: 'Signs in with its own password.' },
    ...(keys || value === 'key'
      ? [{ id: 'key' as const, label: 'SSH key', means: 'Signs in with one of its public keys; no password.' }]
      : []),
    {
      id: 'open',
      label: 'Open access',
      means: `Anyone may sign in under this name: ${openAccessPhrase(proto)}${proto === 'ssh' ? '' : ' is accepted'}.`,
    },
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
 * Where a session lands once signed in: the default or one of the
 * backends, from a list, then the chosen one's settings.
 */
export function LandingChoice({
  catalog,
  draft,
  onChange,
  disabled,
  defaultOption,
  defaultTerm,
}: {
  catalog: Catalog
  draft: LandingDraft
  onChange: (d: LandingDraft) => void
  disabled?: boolean
  /** What the '' choice means here, in place of the default backend. */
  defaultOption?: { label: string; hint: string }
  /** What the '' terminal type means here: the server's, the terminal's own. */
  defaultTerm: { label: string; hint: string }
}) {
  const value = draft.backend
  const options: SelectOption[] = [
    defaultOption !== undefined
      ? { value: '', ...defaultOption }
      : { value: '', label: `Default (${landingTitle(DEFAULT_BACKEND).toLowerCase()})`, hint: 'what a session that names nothing else gets' },
    // Those turned off in Settings are not offered; still the one set, listed and disabled.
    ...catalog.backends
      .filter((b) => b.on || b.name === value)
      .map((b) => ({ value: b.name, label: landingTitle(b.name), hint: b.off ? OFF_HINT : b.summary, disabled: b.off })),
  ]
  if (value !== '' && !options.some((o) => o.value === value)) {
    options.push({ value, label: value, hint: 'not built into this pipelette', disabled: true })
  }
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap gap-4">
        <Select
          label="Lands in"
          value={value}
          onChange={(b) => onChange(draft.withBackend(b, catalog))}
          options={options}
          disabled={disabled}
          width="fixed"
        />
        <Select
          label="Terminal type"
          value={draft.term}
          onChange={(t) => onChange(draft.withTerm(t))}
          options={terminalOptions(catalog, draft.term, defaultTerm)}
          disabled={disabled}
          width="fixed"
        />
      </div>
      {value !== '' && (
        <div className="border-l-2 border-outline-variant pl-4">
          <OptionsForm
            model={draft.options}
            onChange={(m) => onChange(draft.withOptions(m))}
            empty={`${landingTitle(value)} has no settings.`}
          />
        </div>
      )}
    </div>
  )
}

/**
 * The terminal types to choose from: the default ('' — what it means here),
 * then those built in and on; one set but off or unknown stays listed.
 */
export function terminalOptions(catalog: Catalog, value: string, none: { label: string; hint: string }): SelectOption[] {
  const out: SelectOption[] = [
    { value: '', ...none },
    ...catalog.terminals
      .filter((t) => t.on || t.name === value)
      .map((t) => ({ value: t.name, label: t.name, hint: t.off ? OFF_HINT : t.summary, disabled: t.off })),
  ]
  if (value !== '' && !out.some((o) => o.value === value)) out.push({ value, label: `${value} (not built in)`, disabled: true })
  return out
}
