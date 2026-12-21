import { useState, type ReactNode } from 'react'
import { OFF_HINT, type Catalog, type Extension } from '../domain/catalog'
import type { DraftValue, OptionField, OptionsModel } from '../domain/options'
import { useCatalog } from '../catalog'
import { Checkbox, ChoiceCards, Chip, Field, Muted, Note, Overline, Select, Stack, Switch, TextArea, tile, type SelectOption } from '../primitives'

/**
 * The form of an extension's options, drawn from its fields (OptionsModel):
 * plain fields first, advanced ones folded away, each field shown only while
 * its show_if holds, with its help and its default under it.
 */
export function OptionsForm({
  model,
  onChange,
  accounts = [],
  empty,
  shape,
}: {
  model: OptionsModel
  onChange: (m: OptionsModel) => void
  /** The account names, for an `account` field. */
  accounts?: readonly string[]
  /** What to say when the extension has no options; nothing when left out. */
  empty?: ReactNode
  /**
   * How a field is drawn here: itself, another (narrower choices, folded
   * away), or null, not at all: a field another part of the page owns.
   * Its value is kept and sent either way.
   */
  shape?: (f: OptionField) => OptionField | null
}) {
  const catalog = useCatalog()
  if (model.empty) return empty === undefined ? null : <Muted>{empty}</Muted>
  const errors = model.errors()
  const input = (f: OptionField) => (
    <OptionInput
      key={f.name}
      field={f}
      value={model.get(f.name)}
      error={errors.get(f.name)}
      catalog={catalog}
      accounts={accounts}
      onChange={(v) => onChange(model.set(f.name, v))}
    />
  )
  const shown = [...model.basic, ...model.advanced]
    .map((f) => (shape === undefined ? f : shape(f)))
    .filter((f): f is OptionField => f !== null)
  const basic = shown.filter((f) => !f.advanced)
  const advanced = shown.filter((f) => f.advanced)
  if (shown.length === 0) return empty === undefined ? null : <Muted>{empty}</Muted>
  const changedAdvanced = advanced.filter((f) => model.isSet(f.name)).length
  return (
    <Stack gap={4}>
      {model.dropped.length > 0 && (
        <Note tone="warn">
          Stored settings this extension no longer has are left out when saved: {model.dropped.join(', ')}.
        </Note>
      )}
      {sectioned(basic).map(([title, fields], i) =>
        title === '' ? (
          fields.map(input)
        ) : (
          <section key={`section-${i}`} aria-label={title} className={`flex flex-col gap-4 ${i > 0 ? 'mt-2' : ''}`}>
            <Overline as="h3">{title}</Overline>
            {fields.map(input)}
          </section>
        ),
      )}
      {advanced.length > 0 && (
        <Advanced count={advanced.length} set={changedAdvanced}>
          {advanced.map(input)}
        </Advanced>
      )}
    </Stack>
  )
}

/**
 * Settings folded away under "Advanced", saying how many there are and
 * how many are set: rarely changed, out of the way until asked for.
 */
export function Advanced({ count, set, children }: { count: number; set: number; children: ReactNode }) {
  const [open, setOpen] = useState(false)
  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="state-layer -ml-2 flex items-center gap-1.5 rounded-md3-full py-1.5 pr-3 pl-2 text-sm font-medium text-primary"
      >
        <svg viewBox="0 0 24 24" aria-hidden className={`size-5 fill-current transition-transform ${open ? 'rotate-90' : ''}`}>
          <path d="M10 6 8.59 7.41 13.17 12l-4.58 4.59L10 18l6-6z" />
        </svg>
        Advanced
        <span className="font-normal text-on-surface-variant">
          {count} {count === 1 ? 'setting' : 'settings'}
          {set > 0 ? `, ${set} set` : ''}
        </span>
      </button>
      {open && <div className="mt-3 flex flex-col gap-4">{children}</div>}
    </div>
  )
}

/** Fields in their order, grouped by section (plugin.Field.Section): [heading, fields], '' for the unnamed group. */
function sectioned(fields: OptionField[]): [string, OptionField[]][] {
  const out: [string, OptionField[]][] = []
  for (const f of fields) {
    const last = out[out.length - 1]
    if (last !== undefined && last[0] === f.section) last[1].push(f)
    else out.push([f.section, [f]])
  }
  return out
}

/** Under a field: its help, its default, or what is wrong with it. */
function Under({ field, error }: { field: OptionField; error?: string }) {
  const parts: string[] = []
  if (field.help !== '') parts.push(field.help)
  // Cards show what each choice is: the default by its title.
  if (field.choiceInfo.length > 0) {
    if (field.hasDefault) parts.push(`Default: ${field.valueTitle(field.spec.default)}.`)
  } else if (field.defaultText !== '' && field.type !== 'bool') parts.push(`Default: ${field.defaultText}.`)
  if (error === undefined && parts.length === 0) return null
  return (
    <p className={`m-0 mt-1 px-4 text-xs leading-relaxed ${error !== undefined ? 'text-error' : 'text-on-surface-variant'}`}>
      {error ?? parts.join(' ')}
    </p>
  )
}

/** A Select's options for a field that picks one name, with the default and a value no longer offered kept. */
function pickOptions(
  field: OptionField,
  value: string,
  names: string[],
  none: string,
  off_: (name: string) => boolean = () => false,
): SelectOption[] {
  const out: SelectOption[] = []
  if (!field.hasDefault) out.push({ value: '', label: none })
  for (const n of names) {
    out.push({ value: n, label: n, hint: field.hasDefault && n === field.spec.default ? 'default' : undefined })
  }
  if (value !== '' && !names.includes(value)) {
    const off = off_(value)
    out.push({ value, label: off ? value : `${value} (not found)`, hint: off ? OFF_HINT : undefined, disabled: true })
  }
  return out
}

/** One field, edited as its type says. */
function OptionInput({
  field: f,
  value,
  error,
  catalog,
  accounts,
  onChange,
}: {
  field: OptionField
  value: DraftValue
  error?: string
  catalog: Catalog
  accounts: readonly string[]
  onChange: (v: DraftValue) => void
}) {
  const text = typeof value === 'string' ? value : ''
  // Choices that say what they mean: one card each, the choice made
  // reading at a glance; the field's help is a secondary line under them.
  if (f.type === 'choice' && f.choiceInfo.length > 0) {
    const chosen = text !== '' ? text : String(f.spec.default ?? '')
    return (
      <div>
        <div className="mb-2 text-sm font-medium text-on-surface">{f.label}</div>
        <ChoiceCards
          label={f.label}
          value={chosen}
          onChange={onChange}
          options={f.choiceInfo.map((c) => ({ id: c.value, title: c.title, description: c.help }))}
        />
        <Under field={f} error={error} />
      </div>
    )
  }
  switch (f.type) {
    case 'bool':
      return (
        <div className={`${tile} px-4 py-3`}>
          <Switch checked={value === true} onChange={onChange} label={f.label} />
          {f.help !== '' && <p className="m-0 mt-2 text-sm leading-relaxed text-on-surface-variant sm:ml-16">{f.help}</p>}
        </div>
      )
    case 'choice':
    case 'account':
    case 'terminal': {
      const names = f.choices(catalog, accounts)
      const none = f.type === 'account' ? 'No account' : 'Not set'
      return (
        <div>
          <Select
            label={f.label}
            value={text}
            onChange={onChange}
            options={pickOptions(f, text, names, none, (n) => f.type === 'terminal' && catalog.isOff('terminal', n))}
          />
          <Under field={f} error={error} />
        </div>
      )
    }
    case 'strings': {
      if (f.multi) {
        const list = Array.isArray(value) ? value : []
        const names = f.choices(catalog, accounts)
        const toggle = (n: string, on: boolean) =>
          // In the order of the choices, so the same set always reads the same.
          onChange(names.filter((x) => (x === n ? on : list.includes(x))))
        return (
          <div className={`${tile} px-4 py-3`}>
            <div className="text-sm font-medium text-on-surface">{f.label}</div>
            <div className="mt-1 flex flex-wrap gap-x-2">
              {names.map((n) => (
                <Checkbox key={n} checked={list.includes(n)} onChange={(on) => toggle(n, on)} label={n} dense />
              ))}
            </div>
            <Under field={f} error={error} />
          </div>
        )
      }
      return (
        <div>
          <TextArea label={`${f.label} (one a line)`} value={text} onChange={onChange} rows={3} mono />
          <Under field={f} error={error} />
        </div>
      )
    }
    case 'text':
      return (
        <div>
          <TextArea label={f.label} value={text} onChange={onChange} rows={3} />
          <Under field={f} error={error} />
        </div>
      )
    case 'json':
      return (
        <div>
          <TextArea label={`${f.label} (JSON)`} value={text} onChange={onChange} rows={4} mono invalid={error !== undefined} />
          <Under field={f} error={error} />
        </div>
      )
    case 'int':
      return (
        <div className="sm:max-w-xs">
          <Field label={f.label} value={text} onChange={onChange} type="number" />
          <Under field={f} error={error} />
        </div>
      )
    default:
      return (
        <div>
          <Field label={f.label} value={text} onChange={onChange} />
          <Under field={f} error={error} />
        </div>
      )
  }
}

/** The documents an extension implements, each a chip, linked when it has a URL. */
export function SpecChips({ ext }: { ext: Extension }) {
  return (
    <span className="flex flex-wrap items-center gap-1">
      {ext.experimental && <Chip tone="warn">experimental</Chip>}
      {ext.specs.map((s) =>
        s.url !== undefined && s.url !== '' ? (
          <a
            key={s.id}
            href={s.url}
            target="_blank"
            rel="noopener noreferrer"
            title={s.title}
            className="state-layer inline-flex h-7 items-center rounded-md3-s bg-surface-high px-2.5 text-xs font-medium text-on-surface-variant underline decoration-dotted underline-offset-2"
          >
            {s.id}
          </a>
        ) : (
          <span key={s.id} title={s.title}>
            <Chip>{s.id}</Chip>
          </span>
        ),
      )}
      {ext.specs.length === 0 && ext.info.reference !== undefined && (
        <span className="text-xs text-on-surface-variant">{ext.info.reference}</span>
      )}
    </span>
  )
}

