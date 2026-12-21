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
  /** Running, partly running ones included. */
  running: number
  /** Running on some of their addresses only. */
  partial?: number
  failed: number
  disabled: number
  /** Connections open now, over every server. */
  conns: number
  accounts: number
  /** The global connection limit, every server together (Limits). */
  max_conns?: number
  version: string
  /** Live sessions, over every server. */
  sessions: number
  process: ProcessHealth
}

/** The global limits (GET /api/limits) and what they count now. */
export interface Limits {
  /** Connections at most, every server together (1 to 100000; default 256). */
  max_conns: number
  /** Connections open now, every server together. */
  conns: number
}

/** The pipelette process's health (internal/health). */
export interface ProcessHealth {
  /** Resident now; 0 when unknown. */
  rss_bytes: number
  /** The most it may use (GOMEMLIMIT, else its cgroup's); 0 when none is known. */
  limit_bytes: number
  limit_from?: 'GOMEMLIMIT' | 'cgroup'
  heap_in_use_bytes: number
  heap_idle_bytes: number
  goroutines: number
  gc_cycles: number
  go_version: string
  cpus: number
  /** Of the file system holding the state directory; 0 when unknown. */
  disk_free_bytes: number
  disk_total_bytes: number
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
  /** The heading it is listed under in the settings form; absent: the first, unnamed group. */
  section?: string
  /** Its name in a summary ("Borders: ascii"); absent: label. */
  short?: string
  /** Shown only when every named field has this value. */
  show_if?: Record<string, unknown>
  /**
   * A choice field's choices as people read them, one per choice in its
   * order: drawn as cards, the help under them.
   */
  choice_info?: ChoiceInfo[]
}

/** One choice of a choice field as people read it (plugin.ChoiceInfo). */
export interface ChoiceInfo {
  value: string
  /** "Anyone". */
  title: string
  /** What it does, in a sentence. */
  help: string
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
   * server type has no accounts (the small services).
   */
  auth?: AuthMethod[] | null
  /**
   * A protocol's devices carried natively beyond the stream (plugin.Info
   * Native). A backend on another device runs with the server emulating it.
   */
  native?: Device[] | null
  /**
   * What a protocol's accounts are (plugin.AccountForm), present exactly
   * when it has accounts: the account screens are drawn from it alone.
   */
  account?: AccountFormInfo | null
  /** A protocol's servers, as a new one is offered (plugin.ServerMeta). */
  server?: ServerMetaInfo | null
  /** A backend's landing: its emulation (plugin.Landing). */
  landing?: LandingInfo | null
  /** A terminal type's family: one of the terminal kind's families. */
  family?: string
  /** A terminal type's other TERM values. */
  aliases?: string[] | null
  /** What a terminal type can draw (screen.Features): "colors-256", "line-drawing"... */
  features?: string[] | null
  /** A character set's names (plugin.CharsetMeta); its id is `name`. */
  charset?: CharsetInfo | null
  /** A terminal type's device class and block facts (plugin.TerminalMeta). */
  terminal?: TerminalMeta | null
}

/** What a terminal type is (plugin.TerminalMeta): a character terminal, a block display, a printer. */
export interface TerminalMeta {
  class: 'stream' | 'block' | 'printer'
  block?: BlockMeta | null
}

/** A terminal type's block facts (plugin.BlockMeta): IBM-3279-2-E, family 3270, 24×80 and 24×80. */
export interface BlockMeta {
  /** 3270, 5250, or hp (a stream terminal with HP block mode). */
  family: string
  /** The type as the terminal announces it, upper case; absent for a stream terminal. */
  term?: string
  model?: string
  rows?: number
  cols?: number
  alt_rows?: number
  alt_cols?: number
  color?: boolean
  extended?: boolean
  dynamic?: boolean
  dbcs?: boolean
}

/** A character set as the catalog describes it (plugin.CharsetMeta). */
export interface CharsetInfo {
  /** As PuTTY's "Remote character set" lists it: "ISO-8859-1", "CP437". */
  name: string
  /** "Latin-1, Western Europe". */
  title: string
  /** One of the charset kind's charset_groups. */
  group: string
  /** UTF-8 itself: no translation. */
  utf8?: boolean
}

/** A heading character sets are listed under (plugin.CharsetGroup), in display order. */
export interface CharsetGroupInfo {
  id: string
  title: string
}

/** A way an account signs in (plugin.AuthMethod). */
export type AuthMethod = 'password' | 'publickey'

/** What an application sees of the terminal (plugin.Device, docs/ARCHITECTURE.md). */
export type Device = 'stream' | 'record' | 'form'

/** A backend's emulation, as the admin UI shows it (plugin.Landing). */
export interface LandingInfo {
  /** As a choice: "Test menu". */
  title: string
  /** Ends "lands in ...": "the test menu". */
  phrase: string
  /** One of the backend kind's groups. */
  group: string
  /** The host or system imitated: "Unix (POSIX)"; absent for a test tool. */
  emulates?: string
  device: Device
  /** Its own logon dialog ("MPE HELLO"); absent: the protocol's or the login prompt. */
  logon?: string
  /** Terminal types it suits, best first; absent: any. */
  terms?: string[] | null
}

/**
 * What a protocol's accounts are (plugin.AccountForm): a name and an
 * optional password, SSH keys where the protocol takes them.
 */
export interface AccountFormInfo {
  name: {
    /** "Name", "MPE user". */
    label: string
    /** What is allowed, and how the account logs on. */
    help?: string
    /** A name as it should be written: "MANAGER". */
    example?: string
  }
  password: {
    /** "Password", "User password". */
    label: string
    /** Where it is asked. */
    help?: string
    /** What an account without a password does on this protocol, plainly. */
    none: string
  }
  /** Present only where SSH public keys sign in. */
  keys?: { label: string; help?: string } | null
  /** Its own logon dialog: "MPE HELLO user.PIPELINE". */
  logon?: string
  /**
   * The server options under which nobody signs in, so the accounts go
   * unused, as show_if: a proxy's {auth: "none"}.
   */
  unused_if?: Record<string, unknown>
}

/** How a protocol's servers are offered (plugin.ServerMeta). */
export interface ServerMetaInfo {
  /** The protocol as people name it: "Telnet", "HP NS/VT". */
  title: string
  /** One of the protocol kind's server_groups. */
  group: string
  /** The port suggested for a new server. */
  port: number
  /** Its connections are terminal sessions running an emulation. */
  emulation?: boolean
  /** The protocol tells the server the client's terminal type. */
  reports_term?: boolean
  /** The terminal type a new server starts with; absent: the default. */
  term?: string
  /** An admin terminal opens sessions on its servers. */
  terminal?: boolean
  /** What the admin terminal's keys do on it, when worth saying. */
  terminal_hint?: string
  /**
   * Present exactly for a proxy (group "proxy"): how a client is set to use
   * it. Its tunnels reach the running pipelette server on the port the
   * client asks for, whatever the host; never outside pipelette.
   */
  proxy?: ProxyMetaInfo
}

/** How a client is set to use a proxy server (plugin.ProxyMeta). */
export interface ProxyMetaInfo {
  /** The proxy type to pick in the client, as PuTTY names it: "HTTP", "SOCKS 5". */
  client_type: string
  /** What else a client should know, in plain words. */
  note?: string
}

/** A heading protocols are listed under (plugin.ServerGroupInfo), in display order. */
export interface ServerGroupInfo {
  id: string
  title: string
  summary: string
}

/** A heading backends are listed under (plugin.GroupInfo), in display order. */
export interface LandingGroupInfo {
  id: string
  title: string
  summary: string
}

/** One registry: its kind and what is registered in it. */
export interface CatalogKind {
  kind: string
  extensions: ExtensionInfo[] | null
  /** The names turned off in Settings: not offered, and refused where used. */
  off?: string[] | null
  /** For the backends: the groups their landings are listed under, in order. */
  groups?: LandingGroupInfo[] | null
  /** For the protocols: the groups their servers are listed under, in order. */
  server_groups?: ServerGroupInfo[] | null
  /** For the terminal types: the families they are listed under, in order. */
  families?: TerminalFamilyInfo[] | null
  /** For the character sets: the groups they are listed under, in order. */
  charset_groups?: CharsetGroupInfo[] | null
}

/** A heading terminal types are listed under (plugin.FamilyInfo), in display order. */
export interface TerminalFamilyInfo {
  id: string
  title: string
  summary: string
}

/** A JSON object of an extension's options, as stored. */
export type Options = Record<string, unknown>

/** partial: running on some of its addresses only (listening says which). */
export type ListenerState = 'running' | 'partial' | 'failed' | 'disabled'

/** One address of a server while it is enabled (server.AddrStatus). */
export interface AddrStatus {
  /** As configured. */
  addr: string
  /** As bound (the port chosen for :0); absent when not open. */
  bound?: string
  /** Why it does not accept connections. */
  error?: string
}

/** What is sent to create or replace a listener (model.Listener). */
export interface ListenerBody {
  name: string
  /** Left out on a settings save: the switch has its own call. */
  enabled?: boolean
  proto: string
  options?: Options
  transport?: string
  transport_options?: Options
  /** The first of addrs. */
  addr: string
  /** Every address it listens on, host:port each. */
  addrs: string[]
  backend?: string
  backend_options?: Options
  term?: string
  /** Every session gets term, whatever the client asks for. */
  term_force?: boolean
  /** The character set the host sends (a charset id); absent: utf-8. */
  charset?: string
  max_conns?: number
}

/** One thing a protocol change does (control.Change). */
export interface ProtocolChangePart {
  part: 'protocol' | 'options' | 'terminal' | 'application' | 'transport' | 'kept' | 'accounts'
  /** reset: to the new protocol's default; cleared: the new protocol has none. */
  action: 'changed' | 'reset' | 'cleared' | 'kept'
  text: string
}

/** An account a protocol change touches (control.AccountFit). */
export interface AccountFit {
  id: number
  uid: string
  name: string
  /** Stored under this name after: the form the new protocol writes. */
  rename?: string
  /** Why it cannot sign in under the new protocol: kept, flagged. */
  problem?: string
}

/** POST /api/listeners/{id}/protocol (control.ProtocolChange). */
export interface ProtocolChange {
  /** After; in a dry run, as it would be, with its state now. */
  server: ListenerView
  dry_run: boolean
  changes: ProtocolChangePart[]
  accounts: AccountFit[]
}

/** A stored listener and what became of it (control.ListenerView). */
export interface ListenerView {
  id: number
  /** Its stable public id (a UUID): what the UI's URLs name it by. */
  uid: string
  name: string
  enabled: boolean
  proto: string
  options?: Options
  transport: string
  transport_options?: Options
  /** The first of addrs. */
  addr: string
  /** Every address it listens on, host:port each; absent from an old server: [addr]. */
  addrs?: string[]
  backend?: string
  backend_options?: Options
  term: string
  term_force?: boolean
  /** The character set its sessions send and read (a charset id). */
  charset: string
  /** Its own connections at most; 0: none of its own (the global limit applies). */
  max_conns: number
  state: ListenerState
  /** Why it is not running when it should be. */
  error?: string
  /** The first address actually bound. */
  bound?: string
  /** Each address while it is enabled, in the order of addrs. */
  listening?: AddrStatus[]
  /** Since when it has been running (ISO time). */
  since?: string
  /** Connections open now. */
  conns: number
  /** Accepted since it started. */
  total: number
  /** Refused over max_conns. */
  refused: number
}

/** A stored server on a checked port (control.PortUser). */
export interface PortUser {
  id: number
  uid: string
  name: string
  addr: string
  state: ListenerState
}

/** A port held near a checked one: by a server (named), or by the host. */
export interface TakenPort {
  port: number
  server?: string
  uid?: string
}

/** GET /api/ports/check: whether a server can listen on an address (control.PortCheck). */
export interface PortCheck {
  addr: string
  port: number
  /** No enabled server is on it and nothing else on the host holds it. */
  free: boolean
  /** The other servers on the port, on an overlapping interface; switched-off ones too. */
  servers: PortUser[]
  /** Something outside pipelette's servers listens there. */
  host: boolean
  /** Why it cannot be opened otherwise ("permission denied"). */
  error?: string
  /** A port a server could open on instead; absent when this one is fine. */
  suggestion?: number
  /** The other ports held within 10 of it. */
  taken: TakenPort[]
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
  /** The TERM its sessions get when the client sends none; none: the server's. */
  term?: string
  /** Its stable public id (a UUID): what the UI's URLs name it by. */
  uid: string
  /** The server it signs in to, fixed at creation. */
  listener_id: number
  name: string
  keys: KeyView[] | null
  backend?: string
  backend_options?: Options
  /** Without one it logs on without a password, unless it has keys: then only a key. */
  has_password: boolean
  /** Its sessions' character set; absent: the server's. */
  charset?: string
  /**
   * Why it cannot sign in on its server's protocol, which it was not made
   * for (the server changed protocol): kept, not loaded, until fixed or
   * removed. Absent: it signs in.
   */
  problem?: string
}

/**
 * POST /api/listeners/{id}/accounts (control.NewAccount). The name is unique
 * on that server (409); keys only where its type takes them (400).
 */
export interface NewAccountBody {
  name: string
  term?: string
  /** None: it logs on without a password (with keys, only with a key). */
  password?: string
  keys?: string[]
  backend?: string
  backend_options?: Options
  /** Absent: the server's character set. */
  charset?: string
}

/**
 * PUT /api/accounts/{id} (control.AccountChange): a partial update, what is
 * left out is kept. Unknown keys are refused. backend_options `{}` clears
 * them; null would keep them.
 */
export interface AccountChangeBody {
  name?: string
  term?: string
  backend?: string
  backend_options?: Options
  /** '' for the server's character set. */
  charset?: string
}

/** GET /api/interfaces: one of the machine's network interfaces. */
export interface NetInterface {
  name: string
  loopback: boolean
  up: boolean
  /** IPv4 first, no prefix length. */
  addrs: string[]
}

/** What an API token may do: read only (GET), or everything but managing tokens. */
export type TokenScope = 'read' | 'full'

/** GET /api/terminals: a terminal session opened from the admin UI (admin/terminals.go). */
export interface TerminalView {
  id: string
  listener_id: number
  listener_uid: string
  server: string
  /** The account it is signed in as; none when it asked at login. */
  account?: string
  /** The browser's address that opened it. */
  opener: string
  started: string
  ended?: string
  reason?: string
  /** The TERM it announces, and gives the protocols that negotiate none. */
  term?: string
  /** Tabs attached now. */
  viewers: number
  cols: number
  rows: number
}

/**
 * GET /api/listeners/<id>/sessions: a live session (admin/sessions.go): a
 * client's, or an admin terminal's (`terminal`, its id; `id` 0 before its
 * protocol has made the session).
 */
export interface LiveSession {
  id: number
  terminal?: string
  listener_uid: string
  server: string
  protocol: string
  user?: string
  remote: string
  /** The server's address it came in on. */
  local?: string
  term?: string
  /** What the client asked for, when the server forces its own or it differs. */
  requested_term?: string
  cols: number
  rows: number
  started: string
  /** The proxy server it came through, by its name; absent for a direct one. */
  proxy?: string
  proxy_uid?: string
  /** The character set it sends and reads, a charset id. */
  charset?: string
  /** Characters sent as "?", the set lacking them. */
  charset_missing?: number
  /** Bytes received that are no character of the set. */
  charset_undefined?: number
}

/** GET /api/logs: one log record (logring.Record). */
export interface LogRecord {
  seq: number
  time: string
  level: 'DEBUG' | 'INFO' | 'WARN' | 'ERROR' | string
  msg: string
  attrs?: Record<string, string>
}

/** GET /api/tokens: an API token, never its secret (store.Token). */
export interface ApiToken {
  id: number
  name: string
  scope: TokenScope
  /** The secret's first characters, "plt_xxxxxx", to recognise it by. */
  prefix: string
  /** RFC 3339. */
  created: string
  /** RFC 3339; absent until first used. */
  last_used?: string
}

/** POST /api/tokens's answer: the token and, this once, its secret. */
export interface NewApiToken extends ApiToken {
  secret: string
}

/** How a connection came: from the network, or the admin UI's terminal. */
export type ConnectionVia = 'network' | 'admin' | 'proxy'

export type ConnectionOutcome = 'open' | 'closed' | 'error' | 'refused'

/**
 * One connection of the log (store.Connection): GET /api/connections and
 * GET /api/listeners/{id}/connections, open ones first, then ended ones
 * newest first. An open one has no id of its own yet (0).
 */
export interface Connection {
  id: number
  listener_id: number
  /** RFC 3339. */
  started: string
  /** RFC 3339; absent while open. */
  ended?: string
  remote: string
  via: ConnectionVia
  /** Who signed in, when someone did. */
  user?: string
  bytes_in: number
  bytes_out: number
  outcome: ConnectionOutcome
  error?: string
  /** The proxy server (listener id) it came through; absent for a direct one. */
  proxy_id?: number
  /** On a proxy server's connection: the server (listener id) its tunnel reached. */
  reached_id?: number
}

/**
 * One call of the admin API's log (GET /api/requests), newest first: every
 * call made with an API token, and every change made signed in (sign-in
 * attempts included); the UI's own reads are not logged.
 */
export interface ApiCall {
  id: number
  /** RFC 3339. */
  at: string
  /** "admin" (signed in), "token:<name>", or "token:?" for an unknown secret. */
  who: string
  method: string
  path: string
  status: number
  duration_ms: number
  remote?: string
}
