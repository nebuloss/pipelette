import type { Device } from '../../api/client'
import { KIND, OFF_HINT, typeLabel, type Catalog, type Extension } from './catalog'

/** What the '' choice means where the landing is picked: "Account's own", "Default (shell)". */
export interface LandingNone {
  label: string
  hint: string
}

/** One entry of the landing choice; a Select option, with its facts as tags. */
export interface LandingOption {
  value: string
  label: string
  hint?: string
  group?: string
  disabled?: boolean
  tags?: string[]
}

/** The heading of backends whose group this UI does not know (a newer server). */
const OTHER_GROUP = 'Other'

/** A device other than the stream, as a fact when the protocol is not known. */
const DEVICE_FACTS: Record<Device, string> = {
  stream: '',
  record: 'Record I/O',
  form: 'Form terminal',
}

/**
 * One backend as a landing: what it is called, what it imitates, what it
 * needs of the terminal, said as short facts.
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

  get device(): Device {
    return this.ext.landing?.device ?? 'stream'
  }

  /** The terminal types it suits, best first; none: any. */
  get terms(): string[] {
    return this.ext.landing?.terms ?? []
  }

  /**
   * "Emulates HP 3000 MPE/iX", "Own logon: MPE HELLO", and, for a record or
   * form device on a known protocol, "Native on HP NS/VT" or "Emulated by
   * the server".
   */
  facts(protocol?: Extension): string[] {
    const l = this.ext.landing
    const out: string[] = []
    if (l?.emulates) out.push(`Emulates ${l.emulates}`)
    if (l?.logon) out.push(`Own logon: ${l.logon}`)
    if (this.device !== 'stream') {
      if (protocol === undefined) out.push(DEVICE_FACTS[this.device])
      else if (protocol.carries(this.device)) out.push(`Native on ${typeLabel(protocol.name)}`)
      else out.push('Emulated by the server')
    }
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
 * The landing choice: the '' entry first, then the backends under their
 * group's heading, in the server's group order and by title within one.
 * Those turned off in Settings are not offered; still the one set, it is
 * listed and disabled, and one not built in is listed as such.
 */
export class LandingMenu {
  constructor(
    private readonly catalog: Catalog,
    readonly value: string,
    private readonly none: LandingNone,
    /** The server's protocol, when known: the device facts depend on it. */
    private readonly proto?: string,
  ) {}

  get protocol(): Extension | undefined {
    return this.proto === undefined ? undefined : this.catalog.extension(KIND.protocol, this.proto)
  }

  /** The chosen backend, when one is chosen and built in. */
  get chosen(): Landing | undefined {
    const e = this.value === '' ? undefined : this.catalog.extension(KIND.backend, this.value)
    return e === undefined ? undefined : new Landing(e)
  }

  get options(): LandingOption[] {
    const groups = this.catalog.landingGroups
    const order = (e: Extension) => {
      const i = groups.findIndex((g) => g.id === e.landing?.group)
      return i < 0 ? groups.length : i
    }
    const heading = (e: Extension) => groups.find((g) => g.id === e.landing?.group)?.title ?? OTHER_GROUP
    const protocol = this.protocol
    const out: LandingOption[] = [{ value: '', ...this.none }]
    const shown = this.catalog.backends
      .filter((b) => b.on || b.name === this.value)
      .sort((a, b) => order(a) - order(b) || a.title.localeCompare(b.title))
    for (const b of shown) {
      out.push({
        value: b.name,
        label: b.title,
        hint: b.off ? OFF_HINT : b.summary,
        group: heading(b),
        disabled: b.off,
        tags: b.off ? [] : new Landing(b).facts(protocol),
      })
    }
    if (this.value !== '' && !out.some((o) => o.value === this.value)) {
      out.push({ value: this.value, label: this.value, hint: 'not built into this pipelette', disabled: true })
    }
    return out
  }
}
