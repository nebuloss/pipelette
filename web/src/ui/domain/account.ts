import type { AccountChangeBody, AccountView, KeyView, NewAccountBody } from '../../api/client'
import type { Tone } from '../styles/tone'
import { DEFAULT_BACKEND, KIND, landingPhrase, openAccessPhrase, typeLabel, type Catalog } from './catalog'
import { OptionsModel } from './options'
import type { Server } from './server'

export { DEFAULT_BACKEND }

/**
 * One SSH public key, read from its authorized_keys line for the screens:
 * its type, its comment, and a short excerpt of the key itself — enough to
 * tell two apart, which the whole base64 blob is too long to do at a glance.
 */
export class SshKey {
  readonly type: string
  readonly blob: string
  readonly comment: string

  constructor(readonly view: KeyView) {
    // Options may come first ("from=… ssh-ed25519 AAAA… me@host"): the type
    // is the first field that looks like one.
    const fields = view.line.trim().split(/\s+/)
    const at = fields.findIndex((f) => /^(ssh-|ecdsa-|sk-)/.test(f))
    const i = at < 0 ? 0 : at
    this.type = fields[i] ?? ''
    this.blob = fields[i + 1] ?? ''
    this.comment = fields.slice(i + 2).join(' ')
  }

  get id(): number {
    return this.view.id
  }

  /** "ed25519", "rsa", "ecdsa-sha2-nistp256"… */
  get shortType(): string {
    return this.type.replace(/^ssh-/, '')
  }

  /** The key's middle, elided: the head is the same for every key of a type. */
  get excerpt(): string {
    const b = this.blob
    if (b.length <= 24) return b
    return `${b.slice(-28, -16)}…${b.slice(-12)}`
  }
}

/** A short statement and how it reads: how an account signs in, how it fares on a server. */
export type Status = { label: string; tone: Tone }

/** An account, with what the list and the page print. */
export class Account {
  readonly keys: SshKey[]

  constructor(readonly view: AccountView) {
    this.keys = (view.keys ?? []).map((k) => new SshKey(k))
  }

  get id(): number {
    return this.view.id
  }

  get name(): string {
    return this.view.name
  }

  /** Its server type: "ssh", "telnet"… */
  get proto(): string {
    return this.view.proto
  }

  /** "SSH", "Telnet", "Raw TCP". */
  get typeLabel(): string {
    return typeLabel(this.proto)
  }

  /** Open access: any password, or none asked over SSH. */
  get open(): boolean {
    return this.view.guest
  }

  get backend(): string {
    return this.view.backend ?? ''
  }

  /** "lands in the test menu". */
  get landing(): string {
    return `lands in ${landingPhrase(this.backend)}`
  }

  /** How it signs in, in plain words: "password or key", "open access: any password"… */
  get signIn(): Status {
    if (this.open) return { label: `open access: ${openAccessPhrase(this.proto)}`, tone: 'ok' }
    const pw = this.view.has_password
    const keys = this.keys.length > 0
    if (pw && keys) return { label: 'password or key', tone: 'neutral' }
    if (keys) return { label: 'key only', tone: 'neutral' }
    if (pw) return { label: 'password', tone: 'neutral' }
    return { label: 'cannot sign in', tone: 'warn' }
  }

  get canLogIn(): boolean {
    return this.view.can_log_in
  }

  /**
   * How it fares on one server of its type: whether that server is up,
   * whether it signs anyone in, and whether it overrides where the account
   * lands.
   */
  on(server: Server, catalog: Catalog): Status {
    const v = server.view
    if (v.state === 'disabled') return { label: 'server switched off', tone: 'neutral' }
    if (v.state === 'failed') return { label: 'server not running', tone: 'error' }
    if (server.loginOff(catalog)) return { label: 'login is off on this server: nobody signs in', tone: 'warn' }
    if (!server.allows(this.id)) return { label: 'not allowed on this server', tone: 'warn' }
    if (!this.canLogIn) return { label: 'cannot sign in yet', tone: 'warn' }
    if (server.forcedBackend !== '') {
      return { label: `signs in; this server forces ${landingPhrase(server.forcedBackend)}`, tone: 'ok' }
    }
    return { label: 'signs in', tone: 'ok' }
  }

  /** The settings PUT /api/accounts/{id} takes, as they are now. */
  draft(catalog: Catalog): AccountDraft {
    return AccountDraft.of(this.view, catalog)
  }
}

/**
 * An account's settings being edited: name, guest, backend and its options.
 * The password and the keys have calls of their own and are not here.
 */
export class AccountDraft {
  private constructor(
    readonly name: string,
    readonly guest: boolean,
    /** '' for the default backend. */
    readonly backend: string,
    readonly backendOptions: OptionsModel,
  ) {}

  static of(v: AccountView, catalog: Catalog): AccountDraft {
    const b = v.backend ?? ''
    return new AccountDraft(
      v.name,
      v.guest,
      b,
      OptionsModel.from(b === '' ? undefined : catalog.extension(KIND.backend, b)?.info.options, v.backend_options),
    )
  }

  withName(name: string): AccountDraft {
    return new AccountDraft(name, this.guest, this.backend, this.backendOptions)
  }

  withGuest(guest: boolean): AccountDraft {
    return new AccountDraft(this.name, guest, this.backend, this.backendOptions)
  }

  withBackend(name: string, catalog: Catalog): AccountDraft {
    if (name === this.backend) return this
    return new AccountDraft(
      this.name,
      this.guest,
      name,
      OptionsModel.from(name === '' ? undefined : catalog.extension(KIND.backend, name)?.info.options),
    )
  }

  withBackendOptions(o: OptionsModel): AccountDraft {
    return new AccountDraft(this.name, this.guest, this.backend, o)
  }

  errors(): string[] {
    return [...this.backendOptions.errors().values()]
  }

  toWire(): AccountChangeBody {
    return {
      name: this.name.trim(),
      guest: this.guest,
      backend: this.backend,
      backend_options: this.backend === '' ? null : (this.backendOptions.toWire() ?? null),
    }
  }

  sameAs(other: AccountDraft): boolean {
    return JSON.stringify(this.toWire()) === JSON.stringify(other.toWire())
  }
}

/** The fields of a new account that `with` changes. */
type NewPlain = {
  name: string
  /** Open access rather than a password. */
  open: boolean
  password: string
  repeat: string
  /** One authorized_keys line, for a type that takes keys. */
  key: string
}

/**
 * An account being added: for one server type, with copies of it on other
 * types. A copy is an independent account with the same name, sign-in and
 * landing; its keys go only where the type takes keys.
 */
export class NewAccountDraft {
  private constructor(
    readonly proto: string,
    readonly plain: NewPlain,
    /** '' for the default landing. */
    readonly backend: string,
    readonly backendOptions: OptionsModel,
    /** The other types to create it on too. */
    readonly copies: readonly string[],
  ) {}

  static blank(proto: string): NewAccountDraft {
    return new NewAccountDraft(
      proto,
      { name: '', open: false, password: '', repeat: '', key: '' },
      '',
      OptionsModel.from(undefined),
      [],
    )
  }

  with(patch: Partial<NewPlain>): NewAccountDraft {
    return new NewAccountDraft(this.proto, { ...this.plain, ...patch }, this.backend, this.backendOptions, this.copies)
  }

  withBackend(name: string, catalog: Catalog): NewAccountDraft {
    if (name === this.backend) return this
    const options = OptionsModel.from(name === '' ? undefined : catalog.extension(KIND.backend, name)?.info.options)
    return new NewAccountDraft(this.proto, this.plain, name, options, this.copies)
  }

  withBackendOptions(o: OptionsModel): NewAccountDraft {
    return new NewAccountDraft(this.proto, this.plain, this.backend, o, this.copies)
  }

  withCopy(proto: string, on: boolean): NewAccountDraft {
    const next = this.copies.filter((p) => p !== proto)
    if (on) next.push(proto)
    return new NewAccountDraft(this.proto, this.plain, this.backend, this.backendOptions, next)
  }

  get key(): string {
    return this.plain.key.trim()
  }

  /**
   * The copies that would have no way to sign in: a key-only account copied
   * to a type that takes no keys.
   */
  copiesWithoutSignIn(catalog: Catalog): string[] {
    if (this.plain.open || this.plain.password !== '') return []
    return this.copies.filter((p) => !catalog.acceptsKeys(p))
  }

  /** Everything that stops a create, in the order of the form. */
  errors(catalog: Catalog, nameProblem: string): string[] {
    const out: string[] = []
    if (nameProblem !== '') out.push(nameProblem)
    if (!this.plain.open) {
      const keys = catalog.acceptsKeys(this.proto)
      if (this.plain.password === '' && !(keys && this.key !== '')) {
        out.push(keys ? 'Type a password, or paste a key.' : 'Type a password.')
      } else if (this.plain.password !== '' && this.plain.password !== this.plain.repeat) {
        out.push('The two passwords do not match.')
      }
    }
    out.push(...this.backendOptions.errors().values())
    return out
  }

  /** What POST /api/accounts takes, for its own type or a copy's. */
  toWire(catalog: Catalog, proto: string = this.proto): NewAccountBody {
    const open = this.plain.open
    return {
      proto,
      name: this.plain.name.trim(),
      guest: open || undefined,
      password: open || this.plain.password === '' ? undefined : this.plain.password,
      keys: !open && this.key !== '' && catalog.acceptsKeys(proto) ? [this.key] : undefined,
      backend: this.backend === '' ? undefined : this.backend,
      backend_options: this.backend === '' ? undefined : this.backendOptions.toWire(),
    }
  }
}
