import type { Device } from '../../api/client'
import { KIND, OFF_REASON, UNKNOWN_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'

/** What the '' choice means where the application is picked: "The account's choice", "Default (shell)". */
export interface LandingNone {
  label: string
  hint: string
}

/** One entry of the application choice; the backend's Landing, when it is one built in. */
export interface LandingItem extends CatalogItem {
  landing?: Landing
}

/** The heading of backends whose group this UI does not know (a newer server). */
const OTHER_GROUP = 'Other'

/**
 * What a protocol that carries a device itself makes observable, said by
 * what the user sees; nothing is said of a device the server provides on
 * the stream, as everything behind the protocol is pipelette's anyway.
 */
const NATIVE_FACTS: Record<Device, (protocol: string) => string> = {
  stream: () => '',
  record: (p) => `Lines edited by the terminal (${p})`,
  form: (p) => `Native block mode (${p})`,
}

/**
 * One backend as an emulation: what it is called, what it imitates, what
 * it needs of the terminal, said as short facts.
 */
export class Landing {
  constructor(readonly ext: Extension) {}

  get name(): string {
    return this.ext.name
  }

  get title(): string {
    return this.ext.title
  }

  get summary(): string {
    return this.ext.summary
  }

  get emulates(): string {
    return this.ext.landing?.emulates ?? ''
  }

  /** Its own logon dialog ("MPE HELLO"); '' for the protocol's or the login prompt. */
  get logon(): string {
    return this.ext.landing?.logon ?? ''
  }

  get device(): Device {
    return this.ext.landing?.device ?? 'stream'
  }

  /** The terminal types it suits, best first; none: any. */
  get terms(): string[] {
    return this.ext.landing?.terms ?? []
  }

  /**
   * What the protocol does natively for its device, by what the user
   * observes: "Lines edited by the terminal (HP NS/VT)", "Native block mode
   * (Telnet)"; '' on the stream, when the protocol is unknown or does not
   * carry the device itself.
   */
  nativeFact(protocol?: Extension): string {
    if (protocol === undefined || this.device === 'stream' || !protocol.carries(this.device)) return ''
    return NATIVE_FACTS[this.device](protocol.title)
  }

  /** "Emulates HP 3000 MPE/iX", "Own logon: MPE HELLO", and the native fact if any. */
  facts(protocol?: Extension): string[] {
    const out: string[] = []
    if (this.emulates !== '') out.push(`Emulates ${this.emulates}`)
    if (this.logon !== '') out.push(`Own logon: ${this.logon}`)
    const native = this.nativeFact(protocol)
    if (native !== '') out.push(native)
    return out
  }

  /** "Suits hp2392, hp700-92", or '' for any terminal. */
  get suitsLine(): string {
    return this.terms.length === 0 ? '' : `Suits ${this.terms.join(', ')}`
  }

  /**
   * The terminal type to offer when the one set is the default: its first
   * suited type built in and on. None when a type is set, or it already
   * suits.
   */
  suggestedTerm(catalog: Catalog, term: string, isDefault: boolean): string | undefined {
    if (!isDefault || this.terms.includes(term)) return undefined
    return this.terms.find((t) => catalog.extension(KIND.terminal, t)?.on === true)
  }
}

/**
 * What a place's terminal can run, where it cannot run every application:
 * a server whose Terminal is IBM displays runs the form applications only.
 * `reason` says why another is not offered.
 */
export interface LandingFilter {
  accept: (l: Landing) => boolean
  reason: string
}

/** IBM displays (a block terminal): the applications on the form device. */
export function blockTerminalFilter(family: string): LandingFilter {
  return {
    accept: (l) => l.device === 'form',
    reason: `IBM ${family} displays run a form application only.`,
  }
}

/**
 * The application choice: the '' entry first, then every backend under its
 * group's heading, in the server's group order and by title within one.
 * Those turned off in Settings are listed, disabled, with the reason; one
 * set that is not built in is listed as such. With a filter, the backends
 * it refuses are left out, but for the one set, listed disabled.
 */
export class LandingMenu {
  constructor(
    private readonly catalog: Catalog,
    readonly value: string,
    private readonly none: LandingNone,
    /** The server's protocol, when known: the native facts depend on it. */
    private readonly proto?: string,
    /** What the terminal can run; none: everything. */
    private readonly filter?: LandingFilter,
  ) {}

  get protocol(): Extension | undefined {
    return this.proto === undefined ? undefined : this.catalog.extension(KIND.protocol, this.proto)
  }

  /** The chosen backend, when one is chosen and built in. */
  get chosen(): Landing | undefined {
    const e = this.value === '' ? undefined : this.catalog.extension(KIND.backend, this.value)
    return e === undefined ? undefined : new Landing(e)
  }

  get items(): LandingItem[] {
    const groups = this.catalog.landingGroups
    const order = (e: Extension) => {
      const i = groups.findIndex((g) => g.id === e.landing?.group)
      return i < 0 ? groups.length : i
    }
    const heading = (e: Extension) => groups.find((g) => g.id === e.landing?.group)?.title ?? OTHER_GROUP
    const out: LandingItem[] = [{ value: '', title: this.none.label, line: this.none.hint }]
    const all = [...this.catalog.backends].sort((a, b) => order(a) - order(b) || a.title.localeCompare(b.title))
    for (const b of all) {
      const landing = new Landing(b)
      if (this.filter !== undefined && !this.filter.accept(landing)) {
        if (b.name === this.value) {
          out.push({ value: b.name, title: b.title, line: b.summary, group: heading(b), disabled: true, reason: this.filter.reason, landing })
        }
        continue
      }
      out.push({
        value: b.name,
        title: b.title,
        line: b.summary,
        group: heading(b),
        disabled: b.off,
        reason: b.off ? OFF_REASON : undefined,
        keywords: [b.name, landing.emulates, landing.logon],
        landing,
      })
    }
    if (this.value !== '' && !out.some((o) => o.value === this.value)) {
      out.push({ value: this.value, title: this.value, line: 'not built into this pipelette', disabled: true, reason: UNKNOWN_REASON })
    }
    return out
  }
}
