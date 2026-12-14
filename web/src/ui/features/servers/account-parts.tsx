import type { Account, LandingDraft } from '../../domain/account'
import { DEFAULT_BACKEND, landingTitle, openAccessPhrase, type Catalog } from '../../domain/catalog'
import { ChoiceCards, Chip } from '../../primitives'
import { OptionsForm } from '../options'

/** How an account signs in on a server of `proto`, as one chip: amber when it cannot. */
export function SignInChip({ account: a, proto }: { account: Account; proto: string }) {
  const s = a.signIn(proto)
  return <Chip tone={s.tone}>{s.label}</Chip>
}

type SignInMode = 'password' | 'open'

/**
 * Password or open access, as two cards saying what each means for this
 * server type: it replaces a "Guest" switch, which said neither.
 */
export function SignInChoice({
  proto,
  keys,
  open,
  onChange,
  disabled,
}: {
  proto: string
  /** The type takes SSH keys: the password card says a key works too. */
  keys: boolean
  open: boolean
  onChange: (open: boolean) => void
  disabled?: boolean
}) {
  return (
    <ChoiceCards<SignInMode>
      label="How it signs in"
      value={open ? 'open' : 'password'}
      onChange={(m) => onChange(m === 'open')}
      disabled={disabled}
      options={[
        {
          id: 'password',
          title: 'Password',
          description: keys ? 'Its own password, or one of its SSH keys.' : 'Its own password.',
        },
        {
          id: 'open',
          title: 'Open access',
          description: `Anyone may sign in under this name: ${openAccessPhrase(proto)}${
            proto === 'ssh' ? '' : ' is accepted'
          }.`,
        },
      ]}
    />
  )
}

/**
 * Where a session lands once signed in: the default or one of the
 * backends, each a card with its summary, then the chosen one's settings.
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
  const cards = [
    {
      id: '',
      title: `Default (${landingTitle(DEFAULT_BACKEND).toLowerCase()})`,
      description: 'What pipelette gives a session that names nothing else.',
    },
    ...catalog.backends.map((b) => ({ id: b.name, title: landingTitle(b.name), description: b.summary })),
  ]
  if (value !== '' && !cards.some((c) => c.id === value)) {
    cards.push({ id: value, title: value, description: 'Not built into this pipelette.' })
  }
  return (
    <div className="flex flex-col gap-4">
      <ChoiceCards
        label="Lands in"
        value={value}
        onChange={(b) => onChange(draft.withBackend(b, catalog))}
        options={cards}
        disabled={disabled}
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
