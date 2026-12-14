/*
 * The admin API's wire types, as internal/admin and internal/control encode
 * them. Field names are the JSON keys, so a value is passed on as it came.
 */

/** GET /api/session, and the answer to signing in. */
export interface Session {
  authenticated: boolean
  version: string
}

/** GET /api/overview. */
export interface Overview {
  /** When this pipelette started (ISO time). */
  started: string
  listeners: number
  running: number
  failed: number
  disabled: number
  /** Connections open now, over every server. */
  conns: number
  accounts: number
  version: string
}

/** A document an extension implements: an RFC, a draft, a manual. */
export interface Spec {
  id: string
  title: string
  url?: string
}

export type Maturity = 'experimental' | 'stable'

/** How an option is edited (plugin.FieldType). */
export type FieldType =
  | 'string'
  | 'text'
  | 'int'
  | 'bool'
  | 'choice'
  | 'strings'
  | 'account'
  | 'terminal'
  | 'json'

/** One option of an extension (plugin.Field). */
export interface FieldSpec {
  /** The JSON key in the extension's options. */
  name: string
  label: string
  type: FieldType
  help?: string
  choices?: string[]
  /** A catalog kind whose names a strings field picks from. */
  choices_from?: string
  /** What the extension uses when the field is absent. */
  default?: unknown
  advanced?: boolean
  /** Shown only when every named field has this value. */
  show_if?: Record<string, unknown>
}

/** One registered extension (plugin.Info). */
export interface ExtensionInfo {
  name: string
  summary: string
  /** Absent or null for an extension that follows a reference instead. */
  specs: Spec[] | null
  reference?: string
  maturity: Maturity
  options?: FieldSpec[]
  /**
   * A protocol's ways for its accounts to sign in. Absent or empty: that
   * server type has no accounts (the small services). Every type with
   * accounts also takes open ones (`guest`).
   */
  auth?: AuthMethod[] | null
}

/** A way an account signs in (plugin.AuthMethod). */
export type AuthMethod = 'password' | 'publickey'

/** One registry: its kind and what is registered in it. */
export interface CatalogKind {
  kind: string
  extensions: ExtensionInfo[] | null
}

/** A JSON object of an extension's options, as stored. */
export type Options = Record<string, unknown>

export type ListenerState = 'running' | 'failed' | 'disabled'

/** What is sent to create or replace a listener (model.Listener). */
export interface ListenerBody {
  name: string
  enabled: boolean
  proto: string
  options?: Options
  transport?: string
  transport_options?: Options
  addr: string
  backend?: string
  backend_options?: Options
  term?: string
  max_conns?: number
}

/** A stored listener and what became of it (control.ListenerView). */
export interface ListenerView {
  id: number
  name: string
  enabled: boolean
  proto: string
  options?: Options
  transport: string
  transport_options?: Options
  addr: string
  backend?: string
  backend_options?: Options
  term: string
  max_conns: number
  state: ListenerState
  /** Why it is not running when it should be. */
  error?: string
  /** The address actually bound. */
  bound?: string
  /** Since when it has been running (ISO time). */
  since?: string
  /** Connections open now. */
  conns: number
  /** Accepted since it started. */
  total: number
  /** Refused over max_conns. */
  refused: number
}

/** One SSH public key of an account. */
export interface KeyView {
  id: number
  /** authorized_keys format. */
  line: string
}

/**
 * An account as the admin API shows it: never the hash (control.AccountView).
 * It belongs to one server, and goes when the server does.
 */
export interface AccountView {
  id: number
  /** The server it signs in to, fixed at creation. */
  listener_id: number
  name: string
  guest: boolean
  keys: KeyView[] | null
  backend?: string
  backend_options?: Options
  has_password: boolean
  can_log_in: boolean
}

/**
 * POST /api/listeners/{id}/accounts (control.NewAccount). The name is unique
 * on that server (409); keys only where its type takes them (400).
 */
export interface NewAccountBody {
  name: string
  password?: string
  guest?: boolean
  keys?: string[]
  backend?: string
  backend_options?: Options
}

/**
 * PUT /api/accounts/{id} (control.AccountChange): a partial update, what is
 * left out is kept. Unknown keys are refused. backend_options `{}` clears
 * them; null would keep them.
 */
export interface AccountChangeBody {
  name?: string
  /** true removes the password. */
  guest?: boolean
  backend?: string
  backend_options?: Options
}

/** GET /api/interfaces: one of the machine's network interfaces. */
export interface NetInterface {
  name: string
  loopback: boolean
  up: boolean
  /** IPv4 first, no prefix length. */
  addrs: string[]
}
