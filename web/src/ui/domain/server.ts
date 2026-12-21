import type { ListenerBody, ListenerView } from '../../api/client'
import type { Tone } from '../styles/tone'
import { LandingDraft } from './account'
import { Address } from './address'
import { DEFAULT_CHARSET, KIND, type Catalog, type Extension, type IBMDisplay } from './catalog'
import { Landing } from './landing'
import { OptionField, OptionsModel } from './options'
import { CLIENT_TERMINAL, CODE_PAGE_OPTION, IBM_OPTION, IBM_TERMINAL } from './server-terminal'

export { CODE_PAGE_OPTION, IBM_OPTION }

/** What the server applies when a field is left out (model.Listener.Normalize). */
export const SERVER_DEFAULTS = {
  transport: 'tcp',
  term: 'vt100',
} as const

/** What a server's own connection limit starts at when one is chosen. */
export const SUGGESTED_MAX_CONNS = 32

/** A server's name, as the server checks it (model.checkName). */
export function nameProblem(name: string, { required }: { required: boolean }): string {
  const n = name.trim()
  if (n === '') return required ? 'A name is required.' : ''
  if ([...n].length > 64) return 'A name has at most 64 characters.'
  if (/[\s\u0000-\u001f\u007f-\u009f]/.test(n)) return 'A name has no spaces.'
  return ''
}

/** A stored server and what became of it: what the list and the page print. */
export class Server {
  constructor(readonly view: ListenerView) {}

  get id(): number {
    return this.view.id
  }

  /** Its stable public id: what its URLs and the UI's API calls name it by. */
  get uid(): string {
    return this.view.uid
  }

  get name(): string {
    return this.view.name
  }

  /**
   * What PUT /api/listeners takes to rename it and change nothing else: the
   * stored settings as they are, not a draft's, which would carry options
   * written out at their defaults.
   */
  renamed(name: string): ListenerBody {
    const v = this.view
    return {
      name,
      enabled: v.enabled,
      proto: v.proto,
      options: v.options,
      transport: v.transport,
      transport_options: v.transport_options,
      addr: this.addrs[0] ?? v.addr,
      addrs: this.addrs,
      backend: v.backend,
      backend_options: v.backend_options,
      term: v.term,
      term_force: v.term_force === true,
      charset: v.charset,
      max_conns: v.max_conns,
    }
  }

  /** Its emulation and terminal type, as the emulation settings edit them. */
  landingDraft(catalog: Catalog): LandingDraft {
    const v = this.view
    return LandingDraft.of(
      v.backend ?? '',
      v.backend_options,
      catalog,
      v.term || SERVER_DEFAULTS.term,
      v.term_force === true,
      v.charset || DEFAULT_CHARSET,
    )
  }

  /**
   * What PUT /api/listeners takes to change its emulation and terminal type
   * alone: the stored settings as they are, those and the character set
   * replaced. Without
   * "enabled": the switch is the authority on whether it is open.
   */
  withLanding(d: LandingDraft): ListenerBody {
    const { enabled: _, ...stored } = this.renamed(this.name)
    return {
      ...stored,
      backend: d.backend === '' ? undefined : d.backend,
      backend_options: d.backend === '' ? undefined : d.options.toWire(),
      term: d.term,
      term_force: d.force,
      charset: d.charset || DEFAULT_CHARSET,
    }
  }

  /** Every address it is set to listen on, in order. */
  get addrs(): string[] {
    const a = this.view.addrs
    return a !== undefined && a.length > 0 ? a : [this.view.addr]
  }

  /** Its first address, as configured. */
  get address(): Address {
    return Address.parse(this.addrs[0] ?? '')
  }

  /** Accepting connections: running, on all its addresses or some. */
  get running(): boolean {
    return this.view.state === 'running' || this.view.state === 'partial'
  }

  /**
   * Where it is served, one per address: the address bound while it runs
   * (the port the system chose for port 0, the interface as bound), else
   * the one configured, with why it is not open when it should be.
   */
  get endpoints(): Endpoint[] {
    const listening = this.view.listening ?? []
    return this.addrs.map((a, i) => {
      const st = listening[i]
      const bound = this.running ? (st?.bound ?? (i === 0 && listening.length === 0 ? this.view.bound : undefined)) : undefined
      const live = bound !== undefined && bound !== ''
      return { address: live ? Address.parse(bound) : Address.parse(a), configured: a, live, error: st?.error ?? '' }
    })
  }

  /** Its first endpoint, and its transport. */
  get endpoint(): { address: Address; live: boolean; transport: string } {
    const e = this.endpoints[0] ?? { address: this.address, live: false }
    const t = this.view.transport
    return { address: e.address, live: e.live, transport: t === 'tls' ? 'TLS' : t === 'tcp' || t === '' ? 'TCP' : t.toUpperCase() }
  }

  /**
   * Where it can be reached: each bound address once running, else what
   * is configured, the wildcards said (see listeningLabel).
   */
  get where(): string {
    return this.endpoints.map((e) => listeningLabel(e.address.toString())).join('; ')
  }

  get tone(): Tone {
    switch (this.view.state) {
      case 'running':
        return 'ok'
      case 'partial':
        return 'warn'
      case 'failed':
        return 'error'
      default:
        return 'neutral'
    }
  }

  get stateLabel(): string {
    switch (this.view.state) {
      case 'running':
        return 'running'
      case 'partial':
        return 'partly running'
      case 'failed':
        return 'failed'
      default:
        return 'off'
    }
  }

  get failed(): boolean {
    return this.view.state === 'failed'
  }

  /** The backend it sets for everyone, overriding the accounts'; '' for none. */
  get forcedBackend(): string {
    return this.view.backend ?? ''
  }

  /**
   * Whether its login prompt is switched off (the `login` option of telnet,
   * raw and NS/VT): then nobody is asked anything, and every connection runs
   * as `runsAs`, one of its accounts. A protocol without the option always
   * signs in, or has no accounts.
   */
  loginOff(catalog: Catalog): boolean {
    const field = loginField(catalog, this.view.proto)
    if (field === undefined) return false
    const v = this.view.options?.[LOGIN_OPTION]
    return (v === undefined ? field.default : v) === false
  }

  /**
   * Why nobody signs in on it, so its accounts go unused, when its
   * protocol's account form says when (unused_if) and the options say so
   * now: each such option, with its value now and the others that would
   * use the accounts, as people read them. null: the accounts are used.
   */
  unusedAccounts(catalog: Catalog): { label: string; now: string; use: string[] }[] | null {
    const p = catalog.extension(KIND.protocol, this.view.proto)
    const when = p?.accountForm?.unused_if
    if (p === undefined || when === undefined || when === null) return null
    const out: { label: string; now: string; use: string[] }[] = []
    for (const [name, want] of Object.entries(when)) {
      const spec = p.info.options?.find((f) => f.name === name)
      if (spec === undefined) return null
      const f = new OptionField(spec)
      const stored = this.view.options?.[name]
      const now = stored === undefined ? f.zero : stored
      if (JSON.stringify(now) !== JSON.stringify(want)) return null
      const use =
        f.type === 'bool' ? [f.valueTitle(!(want as boolean))] : (spec.choices ?? []).filter((c) => c !== want).map((c) => f.valueTitle(c))
      out.push({ label: f.label, now: f.valueTitle(now), use })
    }
    return out.length > 0 ? out : null
  }

  /** The IBM displays (3270, 5250) its admin terminal can be: its `ibm` option says which. */
  ibmDisplays(catalog: Catalog): IBMDisplay[] {
    return catalog.ibmDisplays(this.view.proto, this.view.options?.ibm)
  }

  /** The account connections run as with login off (the `account` option); '' when none is named. */
  get runsAs(): string {
    const v = this.view.options?.[ACCOUNT_OPTION]
    return typeof v === 'string' ? v : ''
  }
}

/** The protocol options that switch login off, and name the account that runs without it. */
const LOGIN_OPTION = 'login'
const ACCOUNT_OPTION = 'account'

function loginField(catalog: Catalog, proto: string) {
  return catalog.extension(KIND.protocol, proto)?.info.options?.find((f) => f.name === LOGIN_OPTION && f.type === 'bool')
}

/** One address of a draft, as its row edits it: the interface's host ('' every one) and the port. */
export type AddrRow = { host: string; port: string }

/** Where a server is served, one address. */
export interface Endpoint {
  /** Bound once it runs, else as configured. */
  address: Address
  /** As configured. */
  configured: string
  /** Bound now. */
  live: boolean
  /** Why it does not accept connections; '' when it does, or is not meant to. */
  error: string
}

/** The plain fields of a draft, the ones `with` changes. */
type Plain = {
  name: string
  enabled: boolean
  /** Its addresses, at least one. */
  addrs: readonly AddrRow[]
  term: string
  /** term for every session, whatever the client asks for. */
  termForce: boolean
  /** The character set the host sends (a charset id). */
  charset: string
  /** Its own connections at most; '' for none of its own (max_conns 0). */
  maxConns: string
}

/** Everything a draft holds, for copy. */
type Parts = {
  plain: Plain
  proto: string
  protoOptions: OptionsModel
  transport: string
  transportOptions: OptionsModel
  backend: string
  backendOptions: OptionsModel
}

/**
 * A server being added or edited: an editable copy, immutable like the
 * options it holds, that knows what is wrong with it and what to send.
 *
 * Each address is edited as a host and a port; each extension's options as
 * its own OptionsModel. Changing an extension starts its options afresh:
 * another protocol's settings mean nothing to the new one.
 */
export class ServerDraft {
  private constructor(
    readonly plain: Plain,
    readonly proto: string,
    readonly protoOptions: OptionsModel,
    readonly transport: string,
    readonly transportOptions: OptionsModel,
    /** '' for the account's own backend. */
    readonly backend: string,
    readonly backendOptions: OptionsModel,
  ) {}

  /**
   * A new server: no protocol yet (the dialog asks for one), on no port
   * yet, the default transport that is on, open once saved.
   */
  static blank(catalog: Catalog): ServerDraft {
    const proto = ''
    const ts = catalog.on(KIND.transport)
    const transport = ts.find((t) => t.name === SERVER_DEFAULTS.transport)?.name ?? ts[0]?.name ?? ''
    return new ServerDraft(
      { name: '', enabled: true, addrs: [{ host: '', port: '' }], term: SERVER_DEFAULTS.term, termForce: false, charset: DEFAULT_CHARSET, maxConns: '' },
      proto,
      OptionsModel.from(catalog.extension(KIND.protocol, proto)?.info.options),
      transport,
      OptionsModel.from(catalog.extension(KIND.transport, transport)?.info.options),
      '',
      OptionsModel.from(undefined),
    )
  }

  /** The draft of a stored server, as it is. */
  static of(v: ListenerView, catalog: Catalog): ServerDraft {
    const backend = v.backend ?? ''
    return new ServerDraft(
      {
        name: v.name,
        enabled: v.enabled,
        addrs: new Server(v).addrs.map((a) => {
          const p = Address.parse(a)
          return { host: p.host, port: p.port }
        }),
        term: v.term || SERVER_DEFAULTS.term,
        termForce: v.term_force === true,
        charset: v.charset || DEFAULT_CHARSET,
        maxConns: v.max_conns ? String(v.max_conns) : '',
      },
      v.proto,
      OptionsModel.from(catalog.extension(KIND.protocol, v.proto)?.info.options, v.options),
      v.transport,
      OptionsModel.from(catalog.extension(KIND.transport, v.transport)?.info.options, v.transport_options),
      backend,
      OptionsModel.from(backend === '' ? undefined : catalog.extension(KIND.backend, backend)?.info.options, v.backend_options),
    )
  }

  private copy(o: Partial<Parts>): ServerDraft {
    return new ServerDraft(
      o.plain ?? this.plain,
      o.proto ?? this.proto,
      o.protoOptions ?? this.protoOptions,
      o.transport ?? this.transport,
      o.transportOptions ?? this.transportOptions,
      o.backend ?? this.backend,
      o.backendOptions ?? this.backendOptions,
    )
  }

  with(patch: Partial<Plain>): ServerDraft {
    return this.copy({ plain: { ...this.plain, ...patch } })
  }

  /** Address i changed. */
  withAddr(i: number, patch: Partial<AddrRow>): ServerDraft {
    return this.with({ addrs: this.plain.addrs.map((a, j) => (j === i ? { ...a, ...patch } : a)) })
  }

  /** Another address: on the first one's interface, no port yet. */
  addAddr(): ServerDraft {
    return this.with({ addrs: [...this.plain.addrs, { host: this.plain.addrs[0]?.host ?? '', port: '' }] })
  }

  /** Address i taken out; the last one stays. */
  removeAddr(i: number): ServerDraft {
    if (this.plain.addrs.length <= 1) return this
    return this.with({ addrs: this.plain.addrs.filter((_, j) => j !== i) })
  }

  withProto(name: string, catalog: Catalog): ServerDraft {
    if (name === this.proto) return this
    return this.copy({ proto: name, protoOptions: OptionsModel.from(catalog.extension(KIND.protocol, name)?.info.options) })
  }

  /**
   * A new server's protocol chosen: its options afresh, and the port and
   * terminal type it suggests (plugin.ServerMeta) for those still at the
   * last protocol's suggestion, or unset: what was typed stays.
   */
  pickProtocol(name: string, catalog: Catalog): ServerDraft {
    const before = this.protocol(catalog)
    const after = catalog.extension(KIND.protocol, name)
    let d = this.withProto(name, catalog)
    const port = this.plain.addrs[0]?.port ?? ''
    if (port === '' || port === (before?.usualPort ?? '')) d = d.withAddr(0, { port: after?.usualPort ?? '' })
    const startTerm = (p: Extension | undefined) => (p?.startTerm ?? '') || SERVER_DEFAULTS.term
    if (this.plain.term === startTerm(before)) d = d.with({ term: startTerm(after) })
    // A fixed type means nothing where the client never says its own.
    if (after !== undefined && !after.reportsTerm) d = d.with({ termForce: false })
    return d
  }

  /**
   * "3270" or "5250" when it serves only that IBM family (telnet with its
   * option ibm set so: its Terminal is IBM displays), else ''.
   */
  get ibmFamily(): string {
    if (this.proto !== 'telnet') return ''
    const ibm = this.protoOptions.get(IBM_OPTION)
    return ibm === '3270' || ibm === '5250' ? ibm : ''
  }

  /** Its EBCDIC code page, for IBM displays: "037". */
  get codePage(): string {
    return String(this.protoOptions.get(CODE_PAGE_OPTION))
  }

  withCodePage(cp: string): ServerDraft {
    return this.withProtoOptions(this.protoOptions.set(CODE_PAGE_OPTION, cp))
  }

  /**
   * Its Terminal as the picker holds it (server-terminal.ts): an IBM
   * family, the client's type (term_force off, where the protocol reports
   * one), or the type every session gets.
   */
  terminalValue(catalog: Catalog): string {
    const ibm = this.ibmFamily
    if (ibm !== '') return IBM_TERMINAL + ibm
    const reports = this.protocol(catalog)?.reportsTerm ?? true
    return reports && !this.plain.termForce ? CLIENT_TERMINAL : this.plain.term
  }

  /**
   * Another Terminal chosen. An IBM family sets the option ibm (and an
   * application that is not a form one gives way to the first that is:
   * a block display runs only those); leaving one puts ibm back to its
   * default, by terminal type. The client's type keeps the fallback type;
   * a type is fixed where the client would say its own.
   */
  withTerminal(value: string, catalog: Catalog): ServerDraft {
    if (value === this.terminalValue(catalog)) return this
    const leaveIBM = (d: ServerDraft) => (d.ibmFamily !== '' ? d.withProtoOptions(d.protoOptions.unset(IBM_OPTION)) : d)
    if (value.startsWith(IBM_TERMINAL)) {
      let d = this.withProtoOptions(this.protoOptions.set(IBM_OPTION, value.slice(IBM_TERMINAL.length))).with({ termForce: false })
      if (!d.applicationFits(d.backend, catalog)) d = d.withBackend(firstFormApplication(catalog), catalog)
      return d
    }
    if (value === CLIENT_TERMINAL) return leaveIBM(this).with({ termForce: false })
    const reports = this.protocol(catalog)?.reportsTerm ?? true
    return leaveIBM(this).with({ term: value, termForce: reports })
  }

  /** The device its Terminal gives an application: a form for IBM displays; the stream (with what it can emulate) otherwise. */
  get blockTerminal(): boolean {
    return this.ibmFamily !== ''
  }

  /**
   * Whether its Terminal can run an application ('' the account's choice,
   * which the server replaces where it cannot): IBM displays run the form
   * applications only.
   */
  applicationFits(backend: string, catalog: Catalog): boolean {
    if (backend === '' || !this.blockTerminal) return true
    const e = catalog.extension(KIND.backend, backend)
    return e !== undefined && new Landing(e).device === 'form'
  }

  withBackend(name: string, catalog: Catalog): ServerDraft {
    if (name === this.backend) return this
    return this.copy({
      backend: name,
      backendOptions: OptionsModel.from(name === '' ? undefined : catalog.extension(KIND.backend, name)?.info.options),
    })
  }

  withBackendOptions(o: OptionsModel): ServerDraft {
    return this.copy({ backendOptions: o })
  }

  withProtoOptions(o: OptionsModel): ServerDraft {
    return this.copy({ protoOptions: o })
  }

  withTransport(name: string, catalog: Catalog): ServerDraft {
    if (name === this.transport) return this
    return this.copy({
      transport: name,
      transportOptions: OptionsModel.from(catalog.extension(KIND.transport, name)?.info.options),
    })
  }

  withTransportOptions(o: OptionsModel): ServerDraft {
    return this.copy({ transportOptions: o })
  }

  /** Its addresses, in order. */
  get addresses(): Address[] {
    return this.plain.addrs.map((a) => new Address(a.host, a.port))
  }

  /** Its first address. */
  get address(): Address {
    return this.addresses[0] ?? new Address('', '')
  }

  /**
   * For each address, the earlier one it overlaps (its index), or -1: the
   * server would fail to open the second.
   */
  get overlaps(): number[] {
    const as = this.addresses
    return as.map((a, i) => as.slice(0, i).findIndex((b) => a.problem() === '' && b.problem() === '' && a.overlaps(b)))
  }

  protocol(catalog: Catalog): Extension | undefined {
    return catalog.extension(KIND.protocol, this.proto)
  }

  /** What the server will call it when the name is left empty. */
  get defaultName(): string {
    return `${this.proto}@${this.address.toString()}`
  }

  /** Everything that stops a save, in the order of the form. */
  errors(): string[] {
    const out: string[] = []
    if (this.proto === '') out.push('Choose a protocol.')
    const n = nameProblem(this.plain.name, { required: false })
    if (n !== '') out.push(n)
    const many = this.plain.addrs.length > 1
    this.addresses.forEach((a, i) => {
      const p = a.problem()
      if (p !== '') out.push(many ? `Address ${i + 1}: ${p}` : p)
    })
    this.overlaps.forEach((j, i) => {
      if (j >= 0) out.push(`Address ${i + 1} overlaps address ${j + 1}: the same port on the same interface.`)
    })
    const m = this.plain.maxConns.trim()
    if (m !== '' && (!/^\d+$/.test(m) || Number(m) < 1 || Number(m) > 1_000_000)) {
      out.push('Connections at most is a whole number, 1 or more.')
    }
    for (const model of [this.protoOptions, this.backendOptions, this.transportOptions]) {
      out.push(...model.errors().values())
    }
    return out
  }

  /** What POST and PUT /api/listeners take. */
  toWire(): ListenerBody {
    const m = this.plain.maxConns.trim()
    return {
      name: this.plain.name.trim(),
      enabled: this.plain.enabled,
      proto: this.proto,
      options: this.protoOptions.toWire(),
      transport: this.transport,
      transport_options: this.transportOptions.toWire(),
      addr: this.address.toString(),
      addrs: this.addresses.map((a) => a.toString()),
      backend: this.backend === '' ? undefined : this.backend,
      backend_options: this.backend === '' ? undefined : this.backendOptions.toWire(),
      term: this.plain.term,
      term_force: this.plain.termForce,
      charset: this.plain.charset || DEFAULT_CHARSET,
      max_conns: m === '' ? 0 : Number(m),
    }
  }

  /** Two drafts that would send the same thing are the same. */
  sameAs(other: ServerDraft): boolean {
    return JSON.stringify(this.toWire()) === JSON.stringify(other.toWire())
  }
}

/** The first form application that is on (the forms application); '' when there is none. */
function firstFormApplication(catalog: Catalog): string {
  return catalog.on(KIND.backend).find((b) => new Landing(b).device === 'form')?.name ?? ''
}

/**
 * An address as the UI says it: a server on every interface (":port", which
 * Go reports as "[::]:port", or "0.0.0.0:port") is "all interfaces".
 */
export function listeningLabel(addr: string): string {
  const m = /^(.*):(\d+)$/.exec(addr)
  if (m === null) return addr
  const [, host, port] = m
  if (host === '' || host === '[::]' || host === '::' || host === '0.0.0.0') return `all interfaces, port ${port}`
  return addr
}

/** A server as a proxy's Overview lists it: where its tunnels can lead. */
export interface ProxyTarget {
  server: Server
  /** The port a client asks the proxy for: the bound one while it runs. */
  port: string
  /** Running now: a tunnel to its port reaches it. */
  running: boolean
}

/**
 * Where a proxy server's tunnels lead (server.Reach): every other server,
 * by the port a client names; the running ones first, by port, then the
 * others, which a tunnel reaches only once they run.
 */
export function proxyTargets(proxy: Server, all: readonly ListenerView[]): ProxyTarget[] {
  const out = all
    .filter((v) => v.id !== proxy.id)
    .flatMap((v) => {
      const s = new Server(v)
      return s.endpoints.map((e) => ({ server: s, port: e.address.port, running: s.running && e.live }))
    })
  const num = (p: string) => (/^\d+$/.test(p) ? Number(p) : Number.MAX_SAFE_INTEGER)
  return out.sort((a, b) => Number(b.running) - Number(a.running) || num(a.port) - num(b.port) || a.server.name.localeCompare(b.server.name))
}

/**
 * The host a client on another machine names to reach a server: the one it
 * is bound to, else (every interface) the host this page was opened at.
 */
export function clientHost(s: Server, pageHost: string): { host: string; guessed: boolean } {
  const a = s.endpoint.address
  if (!a.allInterfaces) return { host: a.host, guessed: false }
  return { host: pageHost, guessed: true }
}
