import type {
  AccountSpecInfo,
  AuthMethod,
  CatalogKind,
  Device,
  ExtensionInfo,
  LandingGroupInfo,
  LandingInfo,
  ServerGroupInfo,
  ServerMetaInfo,
  Spec,
  TerminalFamilyInfo,
} from '../../api/client'

/** The registries a server or an account picks its extensions from. */
export const KIND = {
  protocol: 'protocol',
  transport: 'transport',
  backend: 'backend',
  terminal: 'terminal',
} as const

/**
 * What an open account asks for, by type: SSH can say "no password needed"
 * in its protocol, so it asks for none; the others prompt and take any.
 */
const OPEN_ACCESS: Record<string, string> = {
  ssh: 'no password asked',
}

/** "any password", or "no password asked" over SSH. */
export function openAccessPhrase(proto: string): string {
  return OPEN_ACCESS[proto] ?? 'any password'
}

/** The emulation (backend) an account or a server gets when it names none (model.DefaultBackend). */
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

  get hasOptions(): boolean {
    return (this.info.options ?? []).length > 0
  }

  /** A protocol's ways for its accounts to sign in; none for one without accounts. */
  get auth(): AuthMethod[] {
    return this.info.auth ?? []
  }

  /** A protocol whose servers have accounts. */
  get hasAccounts(): boolean {
    return this.auth.length > 0
  }

  /** A protocol whose accounts can have SSH keys. */
  get acceptsKeys(): boolean {
    return this.auth.includes('publickey')
  }

  /** A backend's landing (title, group, device...); none from a server that does not say. */
  get landing(): LandingInfo | undefined {
    return this.info.landing ?? undefined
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

  /** Whether a protocol carries a device itself; the stream always. */
  carries(d: Device): boolean {
    return d === 'stream' || (this.info.native ?? []).includes(d)
  }

  /** The documents it implements, as their ids: "RFC 854, RFC 855". */
  get specLine(): string {
    const ids = this.specs.map((s) => s.id)
    if (ids.length === 0) return this.info.reference ?? ''
    return ids.join(', ')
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

  /** The names registered under a kind: a choices_from field's choices. */
  names(kind: string): string[] {
    return this.kind(kind).map((e) => e.name)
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
   * The form of the accounts of a server of that type, when they are more
   * than a name and a password (NS/VT's: MPE users, USER.ACCOUNT).
   */
  accountSpec(proto: string): AccountSpecInfo | undefined {
    return this.accountType(proto)?.info.account ?? undefined
  }

  /** Whether the accounts of a server of that type can have SSH keys. */
  acceptsKeys(proto: string): boolean {
    return this.accountType(proto)?.acceptsKeys === true
  }

  /** "Telnet", "HP NS/VT": a protocol as people name it; its name when not built in. */
  protocolTitle(proto: string): string {
    return this.extension(KIND.protocol, proto)?.title ?? proto
  }

  /** The headings protocols are listed under, in the server's order. */
  get serverGroups(): ServerGroupInfo[] {
    return this.kinds.find((k) => k.kind === KIND.protocol)?.server_groups ?? []
  }

  get transports(): Extension[] {
    return this.kind(KIND.transport)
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

  get terminals(): Extension[] {
    return this.kind(KIND.terminal)
  }

  /** The headings terminal types are listed under, in the server's order. */
  get terminalFamilies(): TerminalFamilyInfo[] {
    return this.kinds.find((k) => k.kind === KIND.terminal)?.families ?? []
  }
}
