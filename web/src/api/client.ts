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
  NetInterface,
  AccountChangeBody,
  AccountView,
  CatalogKind,
  ListenerBody,
  ListenerView,
  NewAccountBody,
  Overview,
  Session,
} from './types'

export * from './types'
export { ApiError, SessionExpiry, messageOf, path, sessionExpiry } from './transport'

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

  get(id: number, signal?: AbortSignal): Promise<ListenerView> {
    return this.http.get<ListenerView>(path`/api/listeners/${id}`, signal)
  }

  /** Stored even when it cannot open: the answer's state and error say so. */
  create(body: ListenerBody): Promise<ListenerView> {
    return this.http.post<ListenerView>('/api/listeners', body)
  }

  /** Replaces it, and restarts it: its open connections are closed. */
  update(id: number, body: ListenerBody): Promise<ListenerView> {
    return this.http.put<ListenerView>(path`/api/listeners/${id}`, body)
  }

  setEnabled(id: number, enabled: boolean): Promise<ListenerView> {
    return this.http.put<ListenerView>(path`/api/listeners/${id}/enabled`, { enabled })
  }

  remove(id: number): Promise<void> {
    return this.http.send('DELETE', path`/api/listeners/${id}`)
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
  async of(serverId: number, signal?: AbortSignal): Promise<AccountView[]> {
    return (await this.http.get<AccountView[] | null>(path`/api/listeners/${serverId}/accounts`, signal)) ?? []
  }

  get(id: number, signal?: AbortSignal): Promise<AccountView> {
    return this.http.get<AccountView>(path`/api/accounts/${id}`, signal)
  }

  /** On one server. The password goes in clear and is hashed by the server. */
  create(serverId: number, body: NewAccountBody): Promise<AccountView> {
    return this.http.post<AccountView>(path`/api/listeners/${serverId}/accounts`, body)
  }

  /** What the body names of name, guest flag and backend. Making it a guest removes its password. */
  update(id: number, body: AccountChangeBody): Promise<AccountView> {
    return this.http.put<AccountView>(path`/api/accounts/${id}`, body)
  }

  /** '' removes password login. */
  setPassword(id: number, password: string): Promise<AccountView> {
    return this.http.put<AccountView>(path`/api/accounts/${id}/password`, { password })
  }

  /** One line of authorized_keys. */
  addKey(id: number, line: string): Promise<AccountView> {
    return this.http.post<AccountView>(path`/api/accounts/${id}/keys`, { line })
  }

  removeKey(id: number, keyId: number): Promise<AccountView> {
    return this.http.delete<AccountView>(path`/api/accounts/${id}/keys/${keyId}`)
  }

  remove(id: number): Promise<void> {
    return this.http.send('DELETE', path`/api/accounts/${id}`)
  }
}

/** The whole API, one resource per field. */
export class Api {
  readonly session: SessionApi
  readonly status: StatusApi
  readonly servers: ServersApi
  readonly accounts: AccountsApi

  constructor(http: HttpTransport) {
    this.session = new SessionApi(http)
    this.status = new StatusApi(http)
    this.servers = new ServersApi(http)
    this.accounts = new AccountsApi(http)
  }
}

export const api = new Api(new HttpTransport(sessionExpiry))
