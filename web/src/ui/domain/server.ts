import type { ListenerBody, ListenerView } from '../../api/client'
import type { Tone } from '../styles/tone'
import { LandingDraft } from './account'
import { Address } from './address'
import { DEFAULT_CHARSET, KIND, type Catalog, type Extension, type IBMDisplay } from './catalog'
import { OptionField, OptionsModel } from './options'
import { IBM_PREFIX } from './protocol'

/** What the server applies when a field is left out (model.Listener.Normalize). */
export const SERVER_DEFAULTS = {
  transport: 'tcp',
  term: 'vt100',
  maxConns: 32,
} as const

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
      addr: v.addr,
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

  get address(): Address {
    return Address.parse(this.view.addr)
  }

  /**
   * Where it is served: the address bound while it runs (the port the
   * system chose for port 0, the interface as bound), else the one
   * configured; and its transport.
   */
  get endpoint(): { address: Address; live: boolean; transport: string } {
    const live = this.view.state === 'running' && (this.view.bound ?? '') !== ''
    const address = live ? Address.parse(this.view.bound ?? '') : this.address
    const t = this.view.transport
    return { address, live, transport: t === 'tls' ? 'TLS' : t === 'tcp' || t === '' ? 'TCP' : t.toUpperCase() }
  }

  /**
   * Where it can be reached: the bound address once running, else what is
   * configured, the wildcards said (see listeningLabel).
   */
  get where(): string {
    return listeningLabel(this.view.state === 'running' && this.view.bound !== undefined ? this.view.bound : this.view.addr)
  }

  get tone(): Tone {
    switch (this.view.state) {
      case 'running':
        return 'ok'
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

/** The telnet option saying which IBM block modes it serves. */
export const IBM_OPTION = 'ibm'
/** The telnet option naming the EBCDIC code page. */
export const CODE_PAGE_OPTION = 'code_page'

/** The protocol options that switch login off, and name the account that runs without it. */
const LOGIN_OPTION = 'login'
const ACCOUNT_OPTION = 'account'

function loginField(catalog: Catalog, proto: string) {
  return catalog.extension(KIND.protocol, proto)?.info.options?.find((f) => f.name === LOGIN_OPTION && f.type === 'bool')
}

/** The plain fields of a draft, the ones `with` changes. */
type Plain = {
  name: string
  enabled: boolean
  host: string
  port: string
  term: string
  /** term for every session, whatever the client asks for. */
  termForce: boolean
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
 * The address is edited as a host and a port; each extension's options as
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
      { name: '', enabled: true, host: '', port: '', term: SERVER_DEFAULTS.term, termForce: false, maxConns: String(SERVER_DEFAULTS.maxConns) },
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
    const addr = Address.parse(v.addr)
    const backend = v.backend ?? ''
    return new ServerDraft(
      {
        name: v.name,
        enabled: v.enabled,
        host: addr.host,
        port: addr.port,
        term: v.term || SERVER_DEFAULTS.term,
        termForce: v.term_force === true,
        maxConns: String(v.max_conns || SERVER_DEFAULTS.maxConns),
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

  withProto(name: string, catalog: Catalog): ServerDraft {
    if (name === this.proto) return this
    return this.copy({ proto: name, protoOptions: OptionsModel.from(catalog.extension(KIND.protocol, name)?.info.options) })
  }

  /**
   * A new server's protocol chosen: its options afresh, and the port and
   * terminal type it suggests (plugin.ServerMeta) for those still at the
   * last protocol's suggestion, or unset: what was typed stays.
   */
  pickProtocol(choice: string, catalog: Catalog): ServerDraft {
    // An IBM host: telnet with its option ibm set.
    const ibm = choice.startsWith(IBM_PREFIX) ? choice.slice(IBM_PREFIX.length) : ''
    const name = ibm !== '' ? 'telnet' : choice
    const before = this.protocol(catalog)
    const after = catalog.extension(KIND.protocol, name)
    let d = this.withProto(name, catalog)
    const port = this.plain.port
    if (port === '' || port === (before?.usualPort ?? '')) d = d.with({ port: after?.usualPort ?? '' })
    const startTerm = (p: Extension | undefined) => (p?.startTerm ?? '') || SERVER_DEFAULTS.term
    if (this.plain.term === startTerm(before)) d = d.with({ term: startTerm(after) })
    if (name === 'telnet') {
      const o = ibm !== '' ? d.protoOptions.set(IBM_OPTION, ibm) : d.protoOptions.unset(IBM_OPTION)
      d = d.withProtoOptions(o)
    }
    return d
  }

  /** The protocol choice it stands at: an IBM host is telnet with the option ibm at 3270 or 5250. */
  get protocolChoice(): string {
    const ibm = this.proto === 'telnet' ? this.protoOptions.get(IBM_OPTION) : ''
    return ibm === '3270' || ibm === '5250' ? IBM_PREFIX + ibm : this.proto
  }

  /** "3270" or "5250" for an IBM host, else ''. */
  get ibmHost(): string {
    const c = this.protocolChoice
    return c.startsWith(IBM_PREFIX) ? c.slice(IBM_PREFIX.length) : ''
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

  /**
   * The emulation and terminal type as stored now, the rest as edited: they
   * are saved by the emulation settings, so a settings edit under way
   * follows them rather than sending the old ones back.
   */
  withStoredLanding(v: ListenerView, catalog: Catalog): ServerDraft {
    const s = ServerDraft.of(v, catalog)
    return this.copy({
      plain: { ...this.plain, term: s.plain.term, termForce: s.plain.termForce },
      backend: s.backend,
      backendOptions: s.backendOptions,
    })
  }

  get address(): Address {
    return new Address(this.plain.host, this.plain.port)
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
    const a = this.address.problem()
    if (a !== '') out.push(a)
    const m = this.plain.maxConns.trim()
    if (m !== '' && (!/^\d+$/.test(m) || Number(m) > 1_000_000)) {
      out.push('Max connections is a whole number, 0 or more.')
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
      backend: this.backend === '' ? undefined : this.backend,
      backend_options: this.backend === '' ? undefined : this.backendOptions.toWire(),
      term: this.plain.term,
      term_force: this.plain.termForce,
      max_conns: m === '' ? 0 : Number(m),
    }
  }

  /** Two drafts that would send the same thing are the same. */
  sameAs(other: ServerDraft): boolean {
    return JSON.stringify(this.toWire()) === JSON.stringify(other.toWire())
  }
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
    .map((v) => {
      const s = new Server(v)
      return { server: s, port: s.endpoint.address.port, running: v.state === 'running' }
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
