import type { AccountChangeBody, AccountView, KeyView, NewAccountBody } from '../../api/client'
import type { Tone } from '../styles/tone'
import { DEFAULT_BACKEND, KIND, type Catalog } from './catalog'
import { OptionsModel } from './options'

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

/** A short statement and how it reads: how an account signs in. */
export type Status = { label: string; tone: Tone }

/**
 * An account of one server: a name and an optional password, SSH keys where
 * the protocol takes them, and its emulation. The screens show one way in at
 * a time (its method): a password, SSH keys, or open (neither: anyone who
 * knows the name logs on). What that means on the server's protocol is the
 * protocol's to say (its account form).
 */
export class Account {
  readonly keys: SshKey[]

  constructor(readonly view: AccountView) {
    this.keys = (view.keys ?? []).map((k) => new SshKey(k))
  }

  get id(): number {
    return this.view.id
  }

  /** Its stable public id: what its URL and the UI's API calls name it by. */
  get uid(): string {
    return this.view.uid
  }

  /** Whether a path's id (a UID) names it. */
  is(id: string): boolean {
    return id === this.view.uid
  }

  get name(): string {
    return this.view.name
  }

  /**
   * Why it cannot sign in on its server's protocol, which it was not made
   * for (the server changed protocol); '' when it signs in. It is kept,
   * unused, until it is fixed or removed.
   */
  get problem(): string {
    return this.view.problem ?? ''
  }

  /** No password and no keys: anyone who knows the name logs on. */
  get open(): boolean {
    return !this.hasPassword && this.keys.length === 0
  }

  /**
   * Its one way to sign in, as the screens show it: a password, keys (with
   * no password), or open (neither). One with both a password and keys
   * (from before, or from the API) reads as password.
   */
  get method(): SignInMethod {
    if (this.hasPassword) return 'password'
    if (this.keys.length > 0) return 'key'
    return 'open'
  }

  get hasPassword(): boolean {
    return this.view.has_password
  }

  get backend(): string {
    return this.view.backend ?? ''
  }

  /** "Application: Test menu". */
  landing(catalog: Catalog): string {
    return `Application: ${catalog.emulationTitle(this.backend)}`
  }

  /** How it signs in, in words: "password", "password or SSH key", "SSH key", "open: no password". */
  get signIn(): Status {
    const pw = this.hasPassword
    const keys = this.keys.length > 0
    if (pw && keys) return { label: 'password or SSH key', tone: 'neutral' }
    if (keys) return { label: 'SSH key', tone: 'neutral' }
    if (pw) return { label: 'password', tone: 'neutral' }
    return { label: 'open: no password', tone: 'ok' }
  }

  /** Its emulation, as it is now, for editing. */
  landingDraft(catalog: Catalog): LandingDraft {
    return LandingDraft.of(this.backend, this.view.backend_options, catalog, this.view.term ?? '', false, this.view.charset ?? '')
  }
}

/** A backend's options model: none for the default. */
function backendOptions(catalog: Catalog, backend: string, values?: Record<string, unknown>): OptionsModel {
  return OptionsModel.from(backend === '' ? undefined : catalog.extension(KIND.backend, backend)?.info.options, values)
}

/**
 * A session's emulation, being edited: a backend and its options, and the
 * terminal type it gets. Where it is a server's, `force` says whether that
 * type is every session's or only the one used when the client sends none;
 * an account's or a session's never forces. The name, sign-in, password and
 * keys have calls of their own.
 */
export class LandingDraft {
  private constructor(
    /** '' for the default backend. */
    readonly backend: string,
    readonly options: OptionsModel,
    /** '' for the default TERM (the server's, or the terminal's own); a server's is always set. */
    readonly term: string,
    /** A server's: term for every session, whatever the client asks for. */
    readonly force: boolean,
    /** The character set the host sends (a charset id); an account's '' is the server's. */
    readonly charset: string,
  ) {}

  static of(
    backend: string,
    values: Record<string, unknown> | undefined,
    catalog: Catalog,
    term = '',
    force = false,
    charset = '',
  ): LandingDraft {
    return new LandingDraft(backend, backendOptions(catalog, backend, values), term, force, charset)
  }

  /** Another backend starts its options afresh. */
  withBackend(name: string, catalog: Catalog): LandingDraft {
    if (name === this.backend) return this
    return new LandingDraft(name, backendOptions(catalog, name), this.term, this.force, this.charset)
  }

  withOptions(o: OptionsModel): LandingDraft {
    return new LandingDraft(this.backend, o, this.term, this.force, this.charset)
  }

  withTerm(term: string): LandingDraft {
    return new LandingDraft(this.backend, this.options, term, this.force, this.charset)
  }

  withForce(force: boolean): LandingDraft {
    return new LandingDraft(this.backend, this.options, this.term, force, this.charset)
  }

  withCharset(charset: string): LandingDraft {
    return new LandingDraft(this.backend, this.options, this.term, this.force, charset)
  }

  errors(): string[] {
    return [...this.options.errors().values()]
  }

  /**
   * An account's PUT body for the landing alone. `{}` rather than null
   * clears the options: the PUT is partial, and null would keep the old
   * backend's.
   */
  toWire(): AccountChangeBody {
    return {
      backend: this.backend,
      backend_options: this.backend === '' ? {} : (this.options.toWire() ?? {}),
      term: this.term,
      charset: this.charset,
    }
  }

  sameAs(other: LandingDraft): boolean {
    return JSON.stringify(this.toWire()) === JSON.stringify(other.toWire()) && this.force === other.force
  }
}

/** How an account signs in: one way at a time, chosen from a list. */
export type SignInMethod = 'password' | 'key' | 'open'

/** The fields of a new account that `with` changes. */
type NewPlain = {
  name: string
  method: SignInMethod
  password: string
  repeat: string
  /** One authorized_keys line, for a server whose type takes keys. */
  key: string
}

/**
 * An account being added to a server: its name, how it signs in (a
 * password, an SSH key where the server's type takes keys, or open: neither),
 * and its emulation. `keys` says whether the server's type takes SSH keys.
 */
export class NewAccountDraft {
  private constructor(
    readonly keys: boolean,
    readonly plain: NewPlain,
    readonly landing: LandingDraft,
  ) {}

  static blank(keys: boolean, catalog: Catalog): NewAccountDraft {
    return new NewAccountDraft(
      keys,
      { name: '', method: 'password', password: '', repeat: '', key: '' },
      LandingDraft.of('', undefined, catalog),
    )
  }

  with(patch: Partial<NewPlain>): NewAccountDraft {
    return new NewAccountDraft(this.keys, { ...this.plain, ...patch }, this.landing)
  }

  withLanding(landing: LandingDraft): NewAccountDraft {
    return new NewAccountDraft(this.keys, this.plain, landing)
  }

  get key(): string {
    return this.plain.key.trim()
  }

  /** Everything that stops a create, in the order of the form. */
  errors(nameProblem: string, passwordLabel = 'password'): string[] {
    const out: string[] = []
    if (nameProblem !== '') out.push(nameProblem)
    if (this.plain.method === 'password') {
      if (this.plain.password === '') out.push(`Type a ${passwordLabel.toLowerCase()}.`)
      else if (this.plain.password !== this.plain.repeat) out.push('The two passwords do not match.')
    }
    if (this.plain.method === 'key' && this.key === '') out.push('Paste a public key: one line of authorized_keys.')
    out.push(...this.landing.errors())
    return out
  }

  /** What POST /api/listeners/{id}/accounts takes: open is neither a password nor keys. */
  toWire(): NewAccountBody {
    const m = this.plain.method
    const b = this.landing.backend
    return {
      name: this.plain.name.trim(),
      password: m === 'password' ? this.plain.password : undefined,
      keys: m === 'key' && this.keys ? [this.key] : undefined,
      backend: b === '' ? undefined : b,
      backend_options: b === '' ? undefined : this.landing.options.toWire(),
      term: this.landing.term === '' ? undefined : this.landing.term,
      charset: this.landing.charset === '' ? undefined : this.landing.charset,
    }
  }
}
