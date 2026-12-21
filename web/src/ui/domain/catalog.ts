import type {
  AccountFormInfo,
  AuthMethod,
  BlockMeta,
  CatalogKind,
  CharsetGroupInfo,
  CharsetInfo,
  Device,
  ExtensionInfo,
  LandingGroupInfo,
  ProxyMetaInfo,
  LandingInfo,
  ServerGroupInfo,
  ServerMetaInfo,
  Spec,
  TerminalFamilyInfo,
  TerminalMeta,
} from '../../api/client'

/** The registries a server or an account picks its extensions from. */
export const KIND = {
  protocol: 'protocol',
  transport: 'transport',
  backend: 'backend',
  terminal: 'terminal',
  charset: 'charset',
  blockMode: 'telnet block mode',
} as const

/** A telnet server's option ibm: which IBM block families it serves. */
const IBM_FAMILIES: Record<string, string[]> = { auto: ['3270', '5250'], '3270': ['3270'], '5250': ['5250'], off: [] }

/** The telnet block mode that serves a block family. */
const BLOCK_MODE: Record<string, string> = { '3270': 'tn3270', '5250': 'tn5250' }

/** An IBM display the admin terminal can be: a block terminal type of the registry, and the screen it opens with. */
export interface IBMDisplay {
  /** 3270 or 5250. */
  family: string
  /** Its family's heading in the registry: "IBM 3270". */
  familyTitle: string
  /** As the terminal announces it: IBM-3279-2-E. */
  term: string
  title: string
  rows: number
  cols: number
}

/** The application (backend) an account or a server gets when it names none (model.DefaultBackend). */
export const DEFAULT_BACKEND = 'shell'

/** One registered extension, with what the screens ask of it. */
export class Extension {
  constructor(
    readonly kind: string,
    readonly info: ExtensionInfo,
    /** Turned off in Settings: not offered, and refused where it is used. */
    readonly off = false,
  ) {}

  get on(): boolean {
    return !this.off
  }

  get name(): string {
    return this.info.name
  }

  get summary(): string {
    return this.info.summary
  }

  get specs(): Spec[] {
    return this.info.specs ?? []
  }

  get experimental(): boolean {
    return this.info.maturity === 'experimental'
  }

  /** A protocol's ways for its accounts to sign in; none for one without accounts. */
  get auth(): AuthMethod[] {
    return this.info.auth ?? []
  }

  /** A protocol whose servers have accounts. */
  get hasAccounts(): boolean {
    return this.auth.length > 0 && this.info.account != null
  }

  /** What its accounts are: name, password, keys; none for a protocol without accounts. */
  get accountForm(): AccountFormInfo | undefined {
    return this.info.account ?? undefined
  }

  /** A backend's landing (title, group, device...); none from a server that does not say. */
  get landing(): LandingInfo | undefined {
    return this.info.landing ?? undefined
  }

  /** A terminal type's class and block facts; none from a server that does not say. */
  get terminal(): TerminalMeta | undefined {
    return this.info.terminal ?? undefined
  }

  /** A character terminal type; one from a server that says no class is taken for one. */
  get isStream(): boolean {
    return (this.terminal?.class ?? 'stream') === 'stream'
  }

  /** A block display's facts (family, screens); none for a character terminal or a printer. */
  get blockDisplay(): BlockMeta | undefined {
    const t = this.terminal
    return t?.class === 'block' ? (t.block ?? undefined) : undefined
  }

  /** A protocol's servers, as a new one is offered; none from a server that does not say. */
  get server(): ServerMetaInfo | undefined {
    return this.info.server ?? undefined
  }

  /**
   * As people name it: "Test menu" (a backend), "Telnet", "HP NS/VT" (a
   * protocol); its name when it says nothing else.
   */
  get title(): string {
    return this.landing?.title ?? this.server?.title ?? this.name
  }

  /** The port a protocol suggests for a new server, as typed; '' when it says none. */
  get usualPort(): string {
    const p = this.server?.port
    return p === undefined || p <= 0 ? '' : String(p)
  }

  /** The terminal type a protocol's new server starts with; '' for the default. */
  get startTerm(): string {
    return this.server?.term ?? ''
  }

  /** A protocol whose sessions run an emulation on a terminal type. */
  get runsEmulation(): boolean {
    return this.server?.emulation === true
  }

  /**
   * A protocol that tells the server the client's terminal type (telnet,
   * SSH). Unknown (a server that does not say): assumed to, as before.
   */
  get reportsTerm(): boolean {
    const m = this.server
    return m === undefined ? true : m.reports_term === true
  }

  /** A protocol whose servers an admin terminal opens a session on. */
  get opensTerminal(): boolean {
    return this.server?.terminal === true
  }

  /** What the admin terminal's keys do on a protocol, when worth saying; '' otherwise. */
  get terminalHint(): string {
    return this.server?.terminal_hint ?? ''
  }

  /**
   * A proxy protocol's client setting (SOCKS, HTTP CONNECT): its tunnels
   * reach pipelette's own servers by port. None for any other protocol.
   */
  get proxy(): ProxyMetaInfo | undefined {
    return this.server?.proxy ?? undefined
  }

  /** A terminal type's family id; '' from a server that does not say. */
  get family(): string {
    return this.info.family ?? ''
  }

  /** A terminal type's other TERM values. */
  get aliases(): string[] {
    return this.info.aliases ?? []
  }

  /** What a terminal type can draw (screen.Features names). */
  get features(): string[] {
    return this.info.features ?? []
  }

  /** A character set's names; none for another kind. */
  get charset(): CharsetInfo | undefined {
    return this.info.charset ?? undefined
  }

  /** Whether a protocol carries a device itself; the stream always. */
  carries(d: Device): boolean {
    return d === 'stream' || (this.info.native ?? []).includes(d)
  }
}

/** What a choice says of an extension turned off in Settings that is still the one chosen. */
export const OFF_HINT = 'turned off in Settings'

/** Why a picker lists an extension it does not let you choose. */
export const OFF_REASON = 'Turned off in Settings: turn it on there to choose it.'
export const UNKNOWN_REASON = 'Not built into this pipelette: still the one set, but refused where it is used.'

/**
 * One entry of a catalog choice (an emulation, a terminal type) as a
 * picker lists it (primitives' PickerItem): the domain orders them, those
 * without a group first.
 */
export interface CatalogItem {
  value: string
  title: string
  line?: string
  group?: string
  disabled?: boolean
  reason?: string
  keywords?: string[]
}

/**
 * Everything built into this pipelette (GET /api/catalog), and which of it
 * is turned off in Settings: read once per sign-in, and again after a switch.
 */
export class Catalog {
  private readonly byKind = new Map<string, Extension[]>()

  constructor(readonly kinds: CatalogKind[]) {
    for (const k of kinds) {
      const off = new Set(k.off ?? [])
      this.byKind.set(
        k.kind,
        (k.extensions ?? []).map((e) => new Extension(k.kind, e, off.has(e.name))),
      )
    }
  }

  /** Whether an extension is turned off in Settings. */
  isOff(kind: string, name: string): boolean {
    return this.extension(kind, name)?.off === true
  }

  /** A kind's extensions that are on: the ones a choice offers. */
  on(kind: string): Extension[] {
    return this.kind(kind).filter((e) => e.on)
  }

  /** The names of a kind's extensions that are on. */
  onNames(kind: string): string[] {
    return this.on(kind).map((e) => e.name)
  }

  /** The kinds, in the server's order. */
  get kindNames(): string[] {
    return this.kinds.map((k) => k.kind)
  }

  kind(name: string): Extension[] {
    return this.byKind.get(name) ?? []
  }

  extension(kind: string, name: string): Extension | undefined {
    return this.kind(kind).find((e) => e.name === name)
  }

  get protocols(): Extension[] {
    return this.kind(KIND.protocol)
  }

  /** The protocol of a server type that has accounts, or nothing. */
  accountType(proto: string): Extension | undefined {
    const p = this.extension(KIND.protocol, proto)
    return p?.hasAccounts === true ? p : undefined
  }

  /**
   * What the accounts of a server of that type are, as the protocol says:
   * the name's label and rules, the password's wording and what having none
   * means, SSH keys where they sign in. None: the type has no accounts.
   */
  accountForm(proto: string): AccountFormInfo | undefined {
    return this.accountType(proto)?.accountForm
  }

  /** "Telnet", "HP NS/VT": a protocol as people name it; its name when not built in. */
  protocolTitle(proto: string): string {
    return this.extension(KIND.protocol, proto)?.title ?? proto
  }

  /** The headings protocols are listed under, in the server's order. */
  get serverGroups(): ServerGroupInfo[] {
    return this.kinds.find((k) => k.kind === KIND.protocol)?.server_groups ?? []
  }

  get backends(): Extension[] {
    return this.kind(KIND.backend)
  }

  /** The headings backends are listed under, in the server's order. */
  get landingGroups(): LandingGroupInfo[] {
    return this.kinds.find((k) => k.kind === KIND.backend)?.groups ?? []
  }

  /** "Test menu": a backend as a choice names it; its name when not built in. */
  landingTitle(backend: string): string {
    return this.extension(KIND.backend, backend)?.title ?? backend
  }

  /** "Shell": a backend as a choice names it, '' being the default backend. */
  emulationTitle(backend: string): string {
    return this.landingTitle(backend === '' ? DEFAULT_BACKEND : backend)
  }

  /** Every terminal type: character terminals, block displays, printers. */
  get terminals(): Extension[] {
    return this.kind(KIND.terminal)
  }

  /** The character terminal types: what a stream session's terminal type is picked from. */
  get streamTerminals(): Extension[] {
    return this.terminals.filter((t) => t.isStream)
  }

  /** The headings terminal types are listed under, in the server's order. */
  get terminalFamilies(): TerminalFamilyInfo[] {
    return this.kinds.find((k) => k.kind === KIND.terminal)?.families ?? []
  }

  get charsets(): Extension[] {
    return this.kind(KIND.charset)
  }

  /**
   * The IBM displays (3270, 5250) a telnet server with that option ibm
   * serves, which the admin terminal can be: none for another protocol.
   */
  ibmDisplays(proto: string, ibm: unknown): IBMDisplay[] {
    if (proto !== 'telnet') return []
    const families = (typeof ibm === 'string' ? IBM_FAMILIES[ibm] : undefined) ?? IBM_FAMILIES.auto ?? []
    const modes = new Set(this.onNames(KIND.blockMode))
    const out: IBMDisplay[] = []
    for (const t of this.on(KIND.terminal)) {
      const b = t.blockDisplay
      if (b === undefined || !families.includes(b.family) || !modes.has(BLOCK_MODE[b.family] ?? '')) continue
      // The screen it shows: the alternate one when the model has one.
      const alt = (b.alt_rows ?? 0) > 0 && (b.alt_cols ?? 0) > 0
      out.push({
        family: b.family,
        familyTitle: this.terminalFamilies.find((f) => f.id === t.family)?.title ?? `IBM ${b.family}`,
        term: b.term ?? t.name.toUpperCase(),
        title: t.summary,
        rows: alt ? b.alt_rows! : (b.rows ?? 24),
        cols: alt ? b.alt_cols! : (b.cols ?? 80),
      })
    }
    return out.sort((a, b) => families.indexOf(a.family) - families.indexOf(b.family) || a.term.localeCompare(b.term, undefined, { numeric: true }))
  }

  /**
   * The IBM block families (3270, 5250) a server of that protocol can serve
   * alone, as a Terminal choice: telnet's, for each block mode built in,
   * with that block mode (off when it is turned off in Settings). None for
   * another protocol.
   */
  ibmFamilies(proto: string): { family: string; mode: Extension }[] {
    if (proto !== 'telnet') return []
    return Object.entries(BLOCK_MODE).flatMap(([family, name]) => {
      const mode = this.extension(KIND.blockMode, name)
      return mode === undefined ? [] : [{ family, mode }]
    })
  }

  /** The headings character sets are listed under, in the server's order. */
  get charsetGroups(): CharsetGroupInfo[] {
    return this.kinds.find((k) => k.kind === KIND.charset)?.charset_groups ?? []
  }

  /** "ISO-8859-1": a character set as PuTTY names it; its id when not built in. */
  charsetName(id: string): string {
    return this.extension(KIND.charset, id === '' ? DEFAULT_CHARSET : id)?.charset?.name ?? id
  }
}

/** The character set a server sends when it names none (model.DefaultCharset). */
export const DEFAULT_CHARSET = 'utf-8'
