import { UNKNOWN_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'

/** What the '' character set means where it is picked: an account's "The server's (UTF-8)". */
export interface CharsetNone {
  label: string
  hint: string
}

/** One entry of the character set choice; the set, when it is one built in. */
export interface CharsetItem extends CatalogItem {
  set?: Extension
}

/** The heading of sets whose group this UI does not know (an older or newer server). */
const OTHER_GROUP = 'Other'

/**
 * The character set choice: the '' entry first (an account's: the
 * server's), then every set under its group's heading, in the server's
 * order: PuTTY's name as the title, what it covers under it. A stored set
 * that is not built in is listed as such.
 */
export class CharsetMenu {
  constructor(
    private readonly catalog: Catalog,
    readonly value: string,
    /** What '' means here; none: a set is always chosen (a server's). */
    private readonly none?: CharsetNone,
  ) {}

  groupTitle(e: Extension): string {
    return this.catalog.charsetGroups.find((g) => g.id === e.charset?.group)?.title ?? OTHER_GROUP
  }

  /** The chosen set, when one is chosen and built in. */
  get chosen(): Extension | undefined {
    return this.value === '' ? undefined : this.catalog.charsets.find((e) => e.name === this.value)
  }

  get items(): CharsetItem[] {
    const groups = this.catalog.charsetGroups
    const order = (e: Extension) => {
      const i = groups.findIndex((g) => g.id === e.charset?.group)
      return i < 0 ? groups.length : i
    }
    const out: CharsetItem[] = this.none === undefined ? [] : [{ value: '', title: this.none.label, line: this.none.hint }]
    // The server lists them in its own order (the specification's): kept within a group.
    const all = this.catalog.charsets.map((e, i) => ({ e, i })).sort((a, b) => order(a.e) - order(b.e) || a.i - b.i)
    for (const { e } of all) {
      out.push({
        value: e.name,
        title: e.charset?.name ?? e.name,
        line: e.charset?.title ?? e.summary,
        group: this.groupTitle(e),
        keywords: [e.name, ...e.aliases],
        set: e,
      })
    }
    if (this.value !== '' && !out.some((o) => o.value === this.value)) {
      out.push({ value: this.value, title: this.value, line: 'not built into this pipelette', disabled: true, reason: UNKNOWN_REASON })
    }
    return out
  }
}
