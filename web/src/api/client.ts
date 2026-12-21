/*
 * The admin API, as one class per resource, sharing one HttpTransport
 * (transport.ts) that owns the timeout, cancellation and the lapsed-session
 * report. Paths are built with the `path` tag, which encodes what it
 * interpolates; a list always comes back as an array.
 *
 * The API calls a server a "listener" (model.Listener); the UI calls it a
 * server, and ServersApi is the one place the two words meet.
 */
import { HttpTransport, path, sessionExpiry, type CallOptions } from './transport'
import type {
  ApiCall,
  ApiToken,
  Connection,
  NetInterface,
  NewApiToken,
  LiveSession,
  Limits,
  LogRecord,
  TerminalView,
  TokenScope,
  AccountChangeBody,
  AccountView,
  CatalogKind,
  ListenerBody,
  ListenerView,
  NewAccountBody,
  Overview,
  PortCheck,
  ProtocolChange,
  Session,
} from './types'

export * from './types'
export { ApiError, SessionExpiry, messageOf, path, sessionExpiry } from './transport'

/**
 * A server or an account, as a path names it: its UID (what the UI's URLs
 * hold) or its row number. The API takes either.
 */
export type ItemId = string | number

/** For the calls whose 401 is their answer; see CallOptions.answersAuth. */
const AUTH: CallOptions = { answersAuth: true }

/** Something every resource has: the transport it talks through. */
abstract class Resource {
  constructor(protected readonly http: HttpTransport) {}
}

/** Signing in and out. There is one admin, and only a password. */
export class SessionApi extends Resource {
  current(signal?: AbortSignal): Promise<Session> {
    return this.http.get<Session>('/api/session', signal, AUTH)
  }

  signIn(password: string): Promise<Session> {
    return this.http.post<Session>('/api/login', { password }, AUTH)
  }

  signOut(): Promise<void> {
    return this.http.send('POST', '/api/logout', AUTH)
  }
}

/** What pipelette is doing, and what it can do. */
export class StatusApi extends Resource {
  overview(signal?: AbortSignal): Promise<Overview> {
    return this.http.get<Overview>('/api/overview', signal)
  }

  /** Every registry and its extensions: protocols, backends, terminals… */
  async catalog(signal?: AbortSignal): Promise<CatalogKind[]> {
    return (await this.http.get<CatalogKind[] | null>('/api/catalog', signal)) ?? []
  }

  /**
   * Turns an extension on or off in Settings (the kind as the catalog names
   * it, "shell command"); answers the new catalog. Off, a protocol, transport
   * or backend stops the servers that use it.
   */
  async setExtension(kind: string, name: string, on: boolean): Promise<CatalogKind[]> {
    return (await this.http.put<CatalogKind[] | null>(path`/api/extensions/${kind}/${name}`, { on })) ?? []
  }

  /** The global limits: connections at most of every server together. */
  limits(signal?: AbortSignal): Promise<Limits> {
    return this.http.get<Limits>('/api/limits', signal)
  }

  /** Sets the connections at most of every server together, at once. */
  setMaxConns(maxConns: number): Promise<Limits> {
    return this.http.put<Limits>('/api/limits', { max_conns: maxConns })
  }

  /** This machine's network interfaces, for a server's interface choice. */
  async interfaces(signal?: AbortSignal): Promise<NetInterface[]> {
    return (await this.http.get<NetInterface[] | null>('/api/interfaces', signal)) ?? []
  }
}

/** The servers ("listeners" on the wire): an address and what serves it. */
export class ServersApi extends Resource {
  async list(signal?: AbortSignal): Promise<ListenerView[]> {
    return (await this.http.get<ListenerView[] | null>('/api/listeners', signal)) ?? []
  }

  get(id: ItemId, signal?: AbortSignal): Promise<ListenerView> {
    return this.http.get<ListenerView>(path`/api/listeners/${id}`, signal)
  }

  /** Stored even when it cannot open: the answer's state and error say so. */
  create(body: ListenerBody): Promise<ListenerView> {
    return this.http.post<ListenerView>('/api/listeners', body)
  }

  /** Replaces it, and restarts it: its open connections are closed. */
  update(id: ItemId, body: ListenerBody): Promise<ListenerView> {
    return this.http.put<ListenerView>(path`/api/listeners/${id}`, body)
  }

  /**
   * Gives it another protocol, the rest adapted by the server (options
   * reset, terminal and application to what the protocol has, accounts
   * checked); with dryRun, changes nothing and says what would.
   */
  changeProtocol(id: ItemId, proto: string, dryRun: boolean): Promise<ProtocolChange> {
    return this.http.post<ProtocolChange>(path`/api/listeners/${id}/protocol` + (dryRun ? '?dry_run=1' : ''), { proto })
  }

  setEnabled(id: ItemId, enabled: boolean): Promise<ListenerView> {
    return this.http.put<ListenerView>(path`/api/listeners/${id}/enabled`, { enabled })
  }

  remove(id: ItemId): Promise<void> {
    return this.http.send('DELETE', path`/api/listeners/${id}`)
  }

  /**
   * Whether a server could listen on addr, before it is saved: who holds the
   * port, a free one instead, the ports held near it. `server` is the one
   * being edited (its own port is not taken); `proto` starts a suggestion for
   * a port below 1024 at its usual test port.
   */
  checkPort(addr: string, { server, proto }: { server?: ItemId; proto?: string }, signal?: AbortSignal): Promise<PortCheck> {
    const q = new URLSearchParams({ addr })
    if (server !== undefined) q.set('listener', String(server))
    if (proto !== undefined && proto !== '') q.set('proto', proto)
    return this.http.get<PortCheck>(`/api/ports/check?${q.toString()}`, signal)
  }
}

/**
 * The accounts people log in as, and how. Each belongs to one server: it is
 * listed and created under it, and changed on its own.
 */
export class AccountsApi extends Resource {
  /** Every server's accounts. */
  async list(signal?: AbortSignal): Promise<AccountView[]> {
    return (await this.http.get<AccountView[] | null>('/api/accounts', signal)) ?? []
  }

  /** One server's accounts. */
  async of(serverId: ItemId, signal?: AbortSignal): Promise<AccountView[]> {
    return (await this.http.get<AccountView[] | null>(path`/api/listeners/${serverId}/accounts`, signal)) ?? []
  }

  get(id: ItemId, signal?: AbortSignal): Promise<AccountView> {
    return this.http.get<AccountView>(path`/api/accounts/${id}`, signal)
  }

  /** On one server. The password goes in clear and is hashed by the server. */
  create(serverId: ItemId, body: NewAccountBody): Promise<AccountView> {
    return this.http.post<AccountView>(path`/api/listeners/${serverId}/accounts`, body)
  }

  /** What the body names of name, emulation and terminal type. */
  update(id: ItemId, body: AccountChangeBody): Promise<AccountView> {
    return this.http.put<AccountView>(path`/api/accounts/${id}`, body)
  }

  /** '' removes the password: the account then logs on without one (with keys, only with a key). */
  setPassword(id: ItemId, password: string): Promise<AccountView> {
    return this.http.put<AccountView>(path`/api/accounts/${id}/password`, { password })
  }

  /** One line of authorized_keys. */
  addKey(id: ItemId, line: string): Promise<AccountView> {
    return this.http.post<AccountView>(path`/api/accounts/${id}/keys`, { line })
  }

  removeKey(id: ItemId, keyId: number): Promise<AccountView> {
    return this.http.delete<AccountView>(path`/api/accounts/${id}/keys/${keyId}`)
  }

  remove(id: ItemId): Promise<void> {
    return this.http.send('DELETE', path`/api/accounts/${id}`)
  }
}

/**
 * The connection log: what came to the servers, open ones first, then ended
 * ones newest first.
 */
export class ConnectionsApi extends Resource {
  /** Every server's; limit up to 500. */
  async all(limit = 500, signal?: AbortSignal): Promise<Connection[]> {
    return (await this.http.get<Connection[] | null>(`/api/connections?limit=${limit}`, signal)) ?? []
  }

  /** One server's; limit up to 500. */
  async of(serverId: ItemId, limit = 200, signal?: AbortSignal): Promise<Connection[]> {
    return (await this.http.get<Connection[] | null>(path`/api/listeners/${serverId}/connections` + `?limit=${limit}`, signal)) ?? []
  }
}

/** The admin API's own log: token calls and signed-in changes, newest first. */
export class ApiCallsApi extends Resource {
  /** limit up to 1000. */
  async list(limit = 1000, signal?: AbortSignal): Promise<ApiCall[]> {
    return (await this.http.get<ApiCall[] | null>(`/api/requests?limit=${limit}`, signal)) ?? []
  }
}

/**
 * API tokens, for agents and scripts (Authorization: Bearer). Managed only
 * signed in: a token calling these is refused (403).
 */
export class TokensApi extends Resource {
  async list(signal?: AbortSignal): Promise<ApiToken[]> {
    return (await this.http.get<ApiToken[] | null>('/api/tokens', signal)) ?? []
  }

  /** The answer carries the secret, this once. 409 on a name in use. */
  create(name: string, scope: TokenScope): Promise<NewApiToken> {
    return this.http.post<NewApiToken>('/api/tokens', { name, scope })
  }

  revoke(id: number): Promise<void> {
    return this.http.send('DELETE', path`/api/tokens/${id}`)
  }
}

/**
 * Terminal sessions: terminals opened on a server from the admin UI, kept
 * by pipelette so they outlive a tab; attach with TerminalSocket.
 */
export class TerminalsApi extends Resource {
  /** Every server's, newest first. */
  async all(signal?: AbortSignal): Promise<TerminalView[]> {
    return (await this.http.get<TerminalView[] | null>('/api/terminals', signal)) ?? []
  }

  async of(serverId: ItemId, signal?: AbortSignal): Promise<TerminalView[]> {
    return (await this.http.get<TerminalView[] | null>(path`/api/listeners/${serverId}/terminals`, signal)) ?? []
  }

  get(id: string, signal?: AbortSignal): Promise<TerminalView> {
    return this.http.get<TerminalView>(path`/api/terminals/${id}`, signal)
  }

  /**
   * account: its UID, to be signed in as already; none to be asked at login.
   * term: the TERM it announces (xterm-256color when left out). 409 when the
   * server is off or full.
   */
  open(
    serverId: ItemId,
    body: { account?: string; backend?: string; backend_options?: Record<string, unknown>; term?: string; cols?: number; rows?: number },
  ): Promise<TerminalView> {
    return this.http.post<TerminalView>(path`/api/listeners/${serverId}/terminals`, body)
  }

  /** Ends a running one; forgets an ended one. */
  close(id: string): Promise<void> {
    return this.http.send('DELETE', path`/api/terminals/${id}`)
  }
}

/** Live sessions: every session open on a server now, a client's or an admin terminal's. */
export class SessionsApi extends Resource {
  async of(serverId: ItemId, signal?: AbortSignal): Promise<LiveSession[]> {
    return (await this.http.get<LiveSession[] | null>(path`/api/listeners/${serverId}/sessions`, signal)) ?? []
  }

  get(id: number | string, signal?: AbortSignal): Promise<LiveSession> {
    return this.http.get<LiveSession>(path`/api/sessions/${id}`, signal)
  }

  /** Disconnects it. */
  close(id: number | string): Promise<void> {
    return this.http.send('DELETE', path`/api/sessions/${id}`)
  }
}

/** What to read of the logs. */
export interface LogQuery {
  level?: 'debug' | 'info' | 'warn' | 'error'
  q?: string
  limit?: number
}

/** pipelette's latest log records, newest first: every server's, or one's. */
export class LogsApi extends Resource {
  private static query(q: LogQuery): string {
    const p = new URLSearchParams()
    if (q.level !== undefined) p.set('level', q.level)
    if (q.q !== undefined && q.q !== '') p.set('q', q.q)
    if (q.limit !== undefined) p.set('limit', String(q.limit))
    const s = p.toString()
    return s === '' ? '' : `?${s}`
  }

  async all(q: LogQuery, signal?: AbortSignal): Promise<LogRecord[]> {
    return (await this.http.get<LogRecord[] | null>('/api/logs' + LogsApi.query(q), signal)) ?? []
  }

  async of(serverId: ItemId, q: LogQuery, signal?: AbortSignal): Promise<LogRecord[]> {
    return (await this.http.get<LogRecord[] | null>(path`/api/listeners/${serverId}/logs` + LogsApi.query(q), signal)) ?? []
  }
}

/** The whole API, one resource per field. */
export class Api {
  readonly session: SessionApi
  readonly status: StatusApi
  readonly servers: ServersApi
  readonly accounts: AccountsApi
  readonly connections: ConnectionsApi
  readonly apiCalls: ApiCallsApi
  readonly tokens: TokensApi
  readonly terminals: TerminalsApi
  readonly sessions: SessionsApi
  readonly logs: LogsApi

  constructor(http: HttpTransport) {
    this.sessions = new SessionsApi(http)
    this.logs = new LogsApi(http)
    this.terminals = new TerminalsApi(http)
    this.connections = new ConnectionsApi(http)
    this.apiCalls = new ApiCallsApi(http)
    this.tokens = new TokensApi(http)
    this.session = new SessionApi(http)
    this.status = new StatusApi(http)
    this.servers = new ServersApi(http)
    this.accounts = new AccountsApi(http)
  }
}

export const api = new Api(new HttpTransport(sessionExpiry))
