import type { Account, LandingDraft, SignInMethod } from '../../domain/account'
import { DEFAULT_BACKEND, landingTitle, openAccessPhrase, type Catalog } from '../../domain/catalog'
import { Chip, Select, type SelectOption } from '../../primitives'
import { OptionsForm } from '../options'

/** How an account signs in on a server of `proto`, as one chip: amber when it cannot. */
export function SignInChip({ account: a, proto }: { account: Account; proto: string }) {
  const s = a.signIn(proto)
  return <Chip tone={s.tone}>{s.label}</Chip>
}

/**
 * How it signs in, one way at a time, from a list: a password, an SSH key
 * (where the server's type takes keys), or open access. Each choice says
 * what it means on this server type.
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
  const options: SelectOption[] = [
    { value: 'password', label: 'Password', hint: 'its own password' },
    ...(keys || value === 'key' ? [{ value: 'key', label: 'SSH key', hint: 'one of its public keys, no password' }] : []),
    {
      value: 'open',
      label: 'Open access',
      hint: `anyone under this name: ${openAccessPhrase(proto)}${proto === 'ssh' ? '' : ' is accepted'}`,
    },
  ]
  return (
    <Select
      label="Signs in with"
      value={value}
      options={options}
      onChange={(m) => onChange(m as SignInMethod)}
      disabled={disabled}
      width="fixed"
    />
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
}: {
  catalog: Catalog
  draft: LandingDraft
  onChange: (d: LandingDraft) => void
  disabled?: boolean
}) {
  const value = draft.backend
  const options: SelectOption[] = [
    { value: '', label: `Default (${landingTitle(DEFAULT_BACKEND).toLowerCase()})`, hint: 'what a session that names nothing else gets' },
    ...catalog.backends.map((b) => ({ value: b.name, label: landingTitle(b.name), hint: b.summary })),
  ]
  if (value !== '' && !options.some((o) => o.value === value)) {
    options.push({ value, label: value, hint: 'not built into this pipelette', disabled: true })
  }
  return (
    <div className="flex flex-col gap-4">
      <Select
        label="Lands in"
        value={value}
        onChange={(b) => onChange(draft.withBackend(b, catalog))}
        options={options}
        disabled={disabled}
        width="fixed"
      />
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
