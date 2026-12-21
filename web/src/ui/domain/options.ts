import type { ChoiceInfo, FieldSpec, FieldType, Options } from '../../api/client'
import type { Catalog } from './catalog'

/**
 * An extension's options, as a form edits them.
 *
 * Each extension describes its options as fields (plugin.Field, from its
 * options.json); the server decodes the options object strictly, so what is
 * sent back holds only those fields' keys, and only the ones that say
 * something: a field left empty or at its default is left out, so a server
 * keeps following the extension's default if that default changes.
 */

/**
 * A field's value while it is edited: text for anything typed (an int, a
 * JSON value and a free list included, so a half-typed value is not lost),
 * a boolean for a switch, a list for a set of checkboxes.
 */
export type DraftValue = string | boolean | string[]

/** What a draft value means once parsed: a JSON value, nothing (left out), or why it is invalid. */
export type Parsed = { value: unknown } | { value?: undefined; error?: string }

function same(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b)
}

const WHOLE = /^-?\d+$/

/** One option of an extension: how it is edited, parsed and compared with its default. */
export class OptionField {
  constructor(readonly spec: FieldSpec) {}

  get name(): string {
    return this.spec.name
  }

  get label(): string {
    return this.spec.label
  }

  get type(): FieldType {
    return this.spec.type
  }

  get help(): string {
    return this.spec.help ?? ''
  }

  get advanced(): boolean {
    return this.spec.advanced === true
  }

  /** The heading it is listed under (plugin.Field.Section); '' for the first, unnamed group. */
  get section(): string {
    return this.spec.section ?? ''
  }

  /** Its name in a summary: short, else its label. */
  get short(): string {
    return this.spec.short ?? this.label
  }

  get hasDefault(): boolean {
    return this.spec.default !== undefined && this.spec.default !== null
  }

  /** A choice field whose choices say what they mean: drawn as cards. */
  get choiceInfo(): ChoiceInfo[] {
    return this.type === 'choice' ? (this.spec.choice_info ?? []) : []
  }

  /** A value as people read it: its choice's title, else the value itself. */
  valueTitle(v: unknown): string {
    if (typeof v === 'boolean') return v ? 'on' : 'off'
    const s = typeof v === 'string' ? v : String(v ?? '')
    return this.choiceInfo.find((c) => c.value === s)?.title ?? s
  }

  /** A strings field picked from a fixed list, drawn as checkboxes. */
  get multi(): boolean {
    return this.type === 'strings' && (this.spec.choices !== undefined || this.spec.choices_from !== undefined)
  }

  /**
   * What the field can be set to, for the fields that pick: a choice's
   * choices, a strings field's (from the catalog when choices_from names a
   * kind), the terminal types, or the accounts.
   */
  choices(catalog: Catalog, accounts: readonly string[]): string[] {
    if (this.spec.choices !== undefined) return this.spec.choices
    // Those turned off in Settings are not offered.
    if (this.spec.choices_from !== undefined) return catalog.onNames(this.spec.choices_from)
    // A terminal option names a character terminal (a fallback for the stream).
    if (this.type === 'terminal') return catalog.streamTerminals.filter((t) => t.on).map((t) => t.name)
    if (this.type === 'account') return [...accounts]
    return []
  }

  /** The JSON value the extension uses when the field is absent. */
  get zero(): unknown {
    if (this.hasDefault) return this.spec.default
    switch (this.type) {
      case 'bool':
        return false
      case 'strings':
        return []
      case 'int':
        return 0
      case 'json':
        return null
      default:
        return ''
    }
  }

  /** A stored JSON value as the editor holds it. */
  toDraft(v: unknown): DraftValue {
    switch (this.type) {
      case 'bool':
        return v === true
      case 'int':
        return typeof v === 'number' ? String(v) : ''
      case 'json':
        return v === undefined || v === null ? '' : JSON.stringify(v, null, 2)
      case 'strings': {
        const list = Array.isArray(v) ? v.map(String) : []
        return this.multi ? list : list.join('\n')
      }
      default:
        return typeof v === 'string' ? v : v === undefined || v === null ? '' : String(v)
    }
  }

  /** The default as the editor holds it: what an untouched field shows. */
  get defaultDraft(): DraftValue {
    return this.toDraft(this.hasDefault ? this.spec.default : undefined)
  }

  /** The editor's value as JSON: undefined when it says nothing. */
  parse(d: DraftValue): Parsed {
    switch (this.type) {
      case 'bool':
        return { value: d === true }
      case 'int': {
        const t = String(d).trim()
        if (t === '') return {}
        if (!WHOLE.test(t)) return { error: `${this.label}: a whole number.` }
        return { value: Number(t) }
      }
      case 'json': {
        const t = String(d).trim()
        if (t === '') return {}
        try {
          return { value: JSON.parse(t) as unknown }
        } catch (err) {
          return { error: `${this.label}: not valid JSON (${err instanceof Error ? err.message : String(err)}).` }
        }
      }
      case 'strings': {
        const list = Array.isArray(d)
          ? d
          : String(d)
              .split('\n')
              .map((s) => s.trim())
              .filter((s) => s !== '')
        // Empty says nothing unless the default is not: then it is a choice.
        if (list.length === 0 && !(this.hasDefault && Array.isArray(this.spec.default) && this.spec.default.length > 0)) {
          return {}
        }
        return { value: list }
      }
      default: {
        const t = String(d)
        return t.trim() === '' ? {} : { value: t }
      }
    }
  }

  /** Whether a parsed value is the default, and so need not be sent. */
  isDefault(value: unknown): boolean {
    if (!this.hasDefault) return false
    if (this.multi && Array.isArray(value) && Array.isArray(this.spec.default)) {
      return same([...value].map(String).sort(), [...this.spec.default].map(String).sort())
    }
    return same(value, this.spec.default)
  }

  /** The default, said in a few words, for under the field. */
  get defaultText(): string {
    if (!this.hasDefault) return ''
    const d = this.spec.default
    if (typeof d === 'boolean') return d ? 'on' : 'off'
    if (Array.isArray(d)) return d.length === 0 ? 'none' : d.join(', ')
    if (typeof d === 'object') return JSON.stringify(d)
    return String(d)
  }
}

/**
 * The options of one extension being edited. Immutable: every change returns
 * a new model, so it can sit in React state as it is.
 */
export class OptionsModel {
  private constructor(
    readonly fields: readonly OptionField[],
    /** The fields given a value, by name; the others show their default. */
    private readonly values: ReadonlyMap<string, DraftValue>,
    /** Stored keys this extension does not describe: dropped on save. */
    readonly dropped: readonly string[],
  ) {}

  /** The model of an extension's fields, filled in from stored options. */
  static from(specs: readonly FieldSpec[] | undefined, raw?: Options | null): OptionsModel {
    const fields = (specs ?? []).map((s) => new OptionField(s))
    const values = new Map<string, DraftValue>()
    const dropped: string[] = []
    for (const [k, v] of Object.entries(raw ?? {})) {
      const f = fields.find((x) => x.name === k)
      if (f === undefined) dropped.push(k)
      else values.set(k, f.toDraft(v))
    }
    return new OptionsModel(fields, values, dropped)
  }

  /** No fields: nothing to draw. */
  get empty(): boolean {
    return this.fields.length === 0
  }

  field(name: string): OptionField | undefined {
    return this.fields.find((f) => f.name === name)
  }

  /** What the field shows: its value, or its default when it has none. */
  get(name: string): DraftValue {
    const v = this.values.get(name)
    if (v !== undefined) return v
    return this.field(name)?.defaultDraft ?? ''
  }

  /** Whether the field holds a value of its own. */
  isSet(name: string): boolean {
    return this.values.has(name)
  }

  set(name: string, value: DraftValue): OptionsModel {
    const next = new Map(this.values)
    next.set(name, value)
    return new OptionsModel(this.fields, next, this.dropped)
  }

  /** Back to its default: the field holds no value of its own. */
  unset(name: string): OptionsModel {
    if (!this.values.has(name)) return this
    const next = new Map(this.values)
    next.delete(name)
    return new OptionsModel(this.fields, next, this.dropped)
  }

  /** The field's value as the extension will read it: for show_if. */
  effective(name: string): unknown {
    const f = this.field(name)
    if (f === undefined) return undefined
    const v = this.values.get(name)
    if (v === undefined) return f.zero
    const p = f.parse(v)
    return 'error' in p || p.value === undefined ? f.zero : p.value
  }

  /** Whether a field is shown: every field its show_if names has the value it asks for. */
  visible(f: OptionField): boolean {
    const cond = f.spec.show_if
    if (cond === undefined) return true
    return Object.entries(cond).every(([other, want]) => same(this.effective(other), want))
  }

  /** The visible fields, plain ones first. */
  get basic(): OptionField[] {
    return this.fields.filter((f) => !f.advanced && this.visible(f))
  }

  get advanced(): OptionField[] {
    return this.fields.filter((f) => f.advanced && this.visible(f))
  }

  /** What is wrong, by field, among the visible ones. */
  errors(): Map<string, string> {
    const out = new Map<string, string>()
    for (const f of this.fields) {
      const v = this.values.get(f.name)
      if (v === undefined || !this.visible(f)) continue
      const p = f.parse(v)
      if ('error' in p && p.error !== undefined) out.set(f.name, p.error)
    }
    return out
  }

  /**
   * The options object to send: the visible fields that say something other
   * than their default, and nothing at all when none does. Invalid fields are
   * left out; errors() is what stops a save.
   */
  toWire(): Options | undefined {
    const out: Options = {}
    for (const f of this.fields) {
      const v = this.values.get(f.name)
      if (v === undefined || !this.visible(f)) continue
      const p = f.parse(v)
      if (p.value === undefined || f.isDefault(p.value)) continue
      out[f.name] = p.value
    }
    return Object.keys(out).length === 0 ? undefined : out
  }

  /**
   * The fields that differ from their default, by their short name and
   * value said shortly ("Borders: ascii", a choice by its title): what a
   * summary lists of the settings.
   */
  get changes(): [string, string][] {
    return Object.entries(this.toWire() ?? {}).map(([name, v]) => {
      const f = this.field(name)
      const said = f !== undefined && f.choiceInfo.length > 0 ? f.valueTitle(v) : sayValue(v)
      return [f?.short ?? name, said]
    })
  }
}

/** A value in a few words: on/off, a list joined, JSON for anything else. */
function sayValue(v: unknown): string {
  if (typeof v === 'boolean') return v ? 'on' : 'off'
  if (Array.isArray(v)) return v.length === 0 ? 'none' : v.map(String).join(', ')
  if (typeof v === 'string' || typeof v === 'number') return String(v)
  return JSON.stringify(v)
}
