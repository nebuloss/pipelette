import type { AccountChangeBody, AccountView, KeyView } from '../../api/client'
import type { Tone } from '../styles/tone'
import { KIND, type Catalog } from './catalog'
import { OptionsModel } from './options'

/** The backend an account gets when it names none (model.DefaultBackend). */
export const DEFAULT_BACKEND = 'shell'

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

/** One way an account logs in, as a chip. */
export type Method = { label: string; tone: Tone }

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

  get backend(): string {
    return this.view.backend ?? ''
  }

  get backendLabel(): string {
    return this.backend === '' ? `${DEFAULT_BACKEND} (default)` : this.backend
  }

  /** How it logs in: a password, its keys, as a guest. */
  get methods(): Method[] {
    const out: Method[] = []
    if (this.view.guest) out.push({ label: 'guest', tone: 'ok' })
    if (this.view.has_password) out.push({ label: 'password', tone: 'neutral' })
    if (this.keys.length > 0) {
      out.push({ label: this.keys.length === 1 ? '1 key' : `${this.keys.length} keys`, tone: 'neutral' })
    }
    return out
  }

  get canLogIn(): boolean {
    return this.view.can_log_in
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
