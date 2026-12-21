import { OFF_REASON, UNKNOWN_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'

/** What the '' terminal type means where it is picked: "Client's offer", "The server's (xterm)". */
export interface TerminalNone {
  label: string
  hint: string
}

/** One entry of the terminal type choice; the type, when it is one built in. */
export interface TerminalItem extends CatalogItem {
  terminal?: TerminalType
}

/** Why a block display or a printer is not offered where a character terminal is picked. */
const BLOCK_REASON = 'a block-mode terminal: an IBM display is opened from New session, on a telnet server that serves it'

/** The heading of terminal types whose family this UI does not know (an older or newer server). */
const OTHER_FAMILY = 'Other'

/** The colour depths, deepest first: only the deepest one a type has is said. */
const COLOURS: [string, string][] = [
  ['colors-256', '256 colours'],
  ['colors-16', '16 colours'],
  ['colors-8', '8 colours'],
]

/** What a terminal type can draw (screen.Features), as the details pane says it. */
const FEATURES: Record<string, string> = {
  truecolor: 'Direct colour',
  bold: 'Bold',
  underline: 'Underline',
  blink: 'Blink',
  reverse: 'Reverse video',
  dim: 'Dim',
  italic: 'Italic',
  'line-drawing': 'Line drawing',
  'line-size': 'Double-size lines',
  'scroll-region': 'Scrolling region',
  'insert-delete': 'Insert and delete lines',
  'utf-8': 'UTF-8',
  alignment: 'Screen alignment test',
  'national-charsets': 'National character sets',
  'soft-labels': 'Soft key labels',
}

/** One terminal type: its names, its family, what it draws. */
export class TerminalType {
  constructor(
    readonly ext: Extension,
    /** Its family's heading. */
    readonly familyTitle: string,
  ) {}

  get name(): string {
    return this.ext.name
  }

  get summary(): string {
    return this.ext.summary
  }

  get aliases(): string[] {
    return this.ext.aliases
  }

  /**
   * "256 colours", "Bold", "Line drawing", "Soft key labels": the deepest
   * colour first ("Monochrome" for none), then the rest in the server's
   * order; a feature this UI does not know is said by its name.
   */
  get features(): string[] {
    const b = this.ext.blockDisplay
    if (b !== undefined) {
      const out = [`${b.rows}×${b.cols}`]
      if ((b.alt_rows ?? 0) > 0) out.push(`Alternate ${b.alt_rows}×${b.alt_cols}`)
      out.push(b.color === true ? 'Colour' : 'Monochrome')
      if (b.extended === true) out.push('Extended attributes')
      if (b.dynamic === true) out.push('Screen size from the query')
      if (b.dbcs === true) out.push('Double-byte (DBCS)')
      return out
    }
    const has = new Set(this.ext.features)
    const colour = COLOURS.find(([f]) => has.has(f))
    const out = [colour?.[1] ?? 'Monochrome']
    for (const f of this.ext.features) {
      if (COLOURS.some(([c]) => c === f)) continue
      out.push(FEATURES[f] ?? f)
    }
    return out
  }
}

/**
 * The terminal type choice: the '' entry first, then every character
 * terminal type under its family's heading, in the server's family order
 * and by name within one. Block displays and printers are not offered: a
 * session's terminal type is picked for its stream, and an IBM display is
 * opened from New session; one already set is listed, disabled, with why.
 * Those turned off in Settings are listed, disabled, with the reason; one
 * set that is not built in is listed as such.
 */
export class TerminalMenu {
  constructor(
    private readonly catalog: Catalog,
    readonly value: string,
    /** What '' means here; none: '' is not a choice (a server's type, always set). */
    private readonly none?: TerminalNone,
  ) {}

  private familyTitle(e: Extension): string {
    return this.catalog.terminalFamilies.find((f) => f.id === e.family)?.title ?? OTHER_FAMILY
  }

  /** The chosen type, when one is chosen and built in. */
  get chosen(): TerminalType | undefined {
    const e = this.value === '' ? undefined : this.catalog.terminals.find((t) => t.name === this.value)
    return e === undefined ? undefined : new TerminalType(e, this.familyTitle(e))
  }

  get items(): TerminalItem[] {
    const families = this.catalog.terminalFamilies
    const order = (e: Extension) => {
      const i = families.findIndex((f) => f.id === e.family)
      return i < 0 ? families.length : i
    }
    const out: TerminalItem[] = this.none === undefined ? [] : [{ value: '', title: this.none.label, line: this.none.hint }]
    const all = [...this.catalog.streamTerminals].sort((a, b) => order(a) - order(b) || a.name.localeCompare(b.name, undefined, { numeric: true }))
    for (const t of all) {
      const terminal = new TerminalType(t, this.familyTitle(t))
      out.push({
        value: t.name,
        title: t.name,
        line: t.summary,
        group: terminal.familyTitle,
        disabled: t.off,
        reason: t.off ? OFF_REASON : undefined,
        keywords: [...t.aliases, terminal.familyTitle],
        terminal,
      })
    }
    const block = this.value === '' ? undefined : this.catalog.terminals.find((t) => t.name === this.value && !t.isStream)
    if (block !== undefined) {
      const terminal = new TerminalType(block, this.familyTitle(block))
      out.push({ value: block.name, title: block.name, line: block.summary, group: terminal.familyTitle, disabled: true, reason: BLOCK_REASON, terminal })
    } else if (this.value !== '' && !out.some((o) => o.value === this.value)) {
      out.push({ value: this.value, title: this.value, line: 'not built into this pipelette', disabled: true, reason: UNKNOWN_REASON })
    }
    return out
  }
}
