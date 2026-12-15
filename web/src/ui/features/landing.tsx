import { KIND, OFF_HINT, type Catalog } from '../domain/catalog'
import { LandingMenu, type LandingNone } from '../domain/landing'
import { settingsHref } from '../route'
import { Button, Chip, InlineLink, Note, Select } from '../primitives'
import { SpecChips } from './options'

/**
 * Where a session lands: the '' entry (the account's own, the default),
 * then the backends under their group's heading, each with its title,
 * summary and facts (what it emulates, its own logon, whether the server's
 * protocol carries its device). Under the choice, the chosen one's summary
 * and facts, and, when it suits some terminal types and the type set is
 * the default, a button to use the first one.
 *
 * The one choice of a landing, on a server's Session card and on an
 * account; LandingMenu decides what is listed.
 */
export function LandingPicker({
  catalog,
  value,
  onChange,
  none,
  proto,
  term,
  disabled,
}: {
  catalog: Catalog
  value: string
  onChange: (backend: string) => void
  /** What '' means here. */
  none: LandingNone
  /** The server's protocol: says whether a record or form device is native. */
  proto?: string
  /**
   * The terminal type where this landing applies (value: the one in force,
   * the default's when isDefault): when it is the default, the chosen
   * landing's own is offered, set by `use`; never changed without a click.
   */
  term?: {
    value: string
    isDefault: boolean
    use: (t: string) => void
    /** What a session gets now, said: "the server's (xterm)". */
    now: string
  }
  disabled?: boolean
}) {
  const menu = new LandingMenu(catalog, value, none, proto)
  const chosen = menu.chosen
  const facts = chosen?.facts(menu.protocol) ?? []
  const suggestion = term === undefined ? undefined : chosen?.suggestedTerm(catalog, term.value, term.isDefault)
  return (
    <div className="flex flex-col gap-2">
      <Select label="Lands in" value={value} onChange={onChange} options={menu.options} disabled={disabled} width="fixed" />
      {chosen !== undefined && (
        <div className="flex flex-col gap-1.5 px-4">
          <span className="text-sm text-on-surface-variant">{chosen.summary}</span>
          <div className="flex flex-wrap items-center gap-1.5">
            {facts.map((f) => (
              <Chip key={f}>{f}</Chip>
            ))}
            {chosen.suitsLine !== '' && <Chip>{chosen.suitsLine}</Chip>}
            <SpecChips ext={chosen.ext} />
          </div>
        </div>
      )}
      {suggestion !== undefined && term !== undefined && (
        <Note>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span>
              {chosen?.title} suits {chosen?.terms.join(', ')}; sessions get {term.now}.
            </span>
            <Button variant="text" size="sm" onClick={() => term.use(suggestion)} disabled={disabled}>
              Use {suggestion}
            </Button>
          </span>
        </Note>
      )}
      {chosen?.ext.off === true && (
        <Note tone="warn">
          {chosen.title} is {OFF_HINT}: choose another, or turn it on again in{' '}
          <InlineLink href={settingsHref(KIND.backend)}>Settings</InlineLink>.
        </Note>
      )}
    </div>
  )
}
