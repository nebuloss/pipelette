import type { ListenerBody, ListenerView } from '../../api/client'
import type { Tone } from '../styles/tone'
import { Address } from './address'
import { KIND, type Catalog, type Extension } from './catalog'
import { OptionsModel } from './options'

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

  get name(): string {
    return this.view.name
  }

  get address(): Address {
    return Address.parse(this.view.addr)
  }

  /** Where it can be reached: the bound address once running, else what is configured. */
  get where(): string {
    return this.view.state === 'running' && this.view.bound !== undefined ? this.view.bound : this.view.addr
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

  /** "account's own" when no backend is forced. */
  get backendLabel(): string {
    return this.forcedBackend !== '' ? this.forcedBackend : "account's own"
  }

  /** The backend it sets for everyone, overriding the accounts'; '' for none. */
  get forcedBackend(): string {
    return this.view.backend ?? ''
  }

  /** Only the accounts it lists sign in, rather than every one of its type. */
  get accountsOnly(): boolean {
    return this.view.accounts_only === true
  }

  /** The account ids it lists, for accounts_only. */
  get accountIds(): number[] {
    return this.view.accounts ?? []
  }

  /** Whether an account of its type may sign in here, as far as the selection goes. */
  allows(accountId: number): boolean {
    return !this.accountsOnly || this.accountIds.includes(accountId)
  }

  /**
   * The settings PUT with a new selection of who signs in: the server as it
   * is stored, so nothing else changes. The settings editor never sends
   * these two fields, which leaves the stored selection alone.
   */
  withAccounts(catalog: Catalog, only: boolean, ids: readonly number[]): ListenerBody {
    return { ...ServerDraft.of(this.view, catalog).toWire(), enabled: this.view.enabled, accounts_only: only, accounts: [...ids] }
  }

  /** Its port, as the screens shorten it beside its name: ":2222". */
  get portLabel(): string {
    return `:${this.address.port}`
  }

  /**
   * Whether its login prompt is switched off (telnet's and raw's `login`
   * option): then nobody signs in, and every connection runs as `runsAs`.
   * A protocol without the option always signs in, or has no accounts.
   */
  loginOff(catalog: Catalog): boolean {
    const field = loginField(catalog, this.view.proto)
    if (field === undefined) return false
    const v = this.view.options?.[LOGIN_OPTION]
    return (v === undefined ? field.default : v) === false
  }

  /** The name connections run as with login off (the `user` option). */
  runsAs(catalog: Catalog): string {
    const v = this.view.options?.[USER_OPTION]
    if (typeof v === 'string' && v !== '') return v
    const d = catalog.extension(KIND.protocol, this.view.proto)?.info.options?.find((f) => f.name === USER_OPTION)?.default
    return typeof d === 'string' ? d : 'guest'
  }
}

/** The protocol options that switch login off, and name who runs without it. */
const LOGIN_OPTION = 'login'
const USER_OPTION = 'user'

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

  /** A new server: the first protocol, on no port yet, open once saved. */
  static blank(catalog: Catalog): ServerDraft {
    const proto = catalog.protocols[0]?.name ?? ''
    const transport = catalog.extension(KIND.transport, SERVER_DEFAULTS.transport)?.name ?? catalog.transports[0]?.name ?? ''
    return new ServerDraft(
      { name: '', enabled: true, host: '', port: '', term: SERVER_DEFAULTS.term, maxConns: String(SERVER_DEFAULTS.maxConns) },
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
    if (this.proto === '') out.push('Choose a type.')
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
      max_conns: m === '' ? 0 : Number(m),
    }
  }

  /** Two drafts that would send the same thing are the same. */
  sameAs(other: ServerDraft): boolean {
    return JSON.stringify(this.toWire()) === JSON.stringify(other.toWire())
  }
}
