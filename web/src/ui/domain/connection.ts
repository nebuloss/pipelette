import type { ApiCall, Connection, ConnectionOutcome } from '../../api/client'
import type { Tone } from '../styles/tone'

/** The outcomes, in the order the filter lists them. */
export const OUTCOMES: readonly ConnectionOutcome[] = ['open', 'closed', 'error', 'refused']

const OUTCOME_TONE: Record<ConnectionOutcome, Tone> = {
  open: 'ok',
  closed: 'neutral',
  error: 'warn',
  refused: 'error',
}

const OUTCOME_LABEL: Record<ConnectionOutcome, string> = {
  open: 'open',
  closed: 'closed',
  error: 'error',
  refused: 'refused',
}

/** One connection of the log, with what the tables ask of it. */
export class ConnectionRecord {
  constructor(
    readonly row: Connection,
    /** Its place in the answer: an open one has no id yet, so keys need it. */
    private readonly index: number,
  ) {}

  /** A React key: the id once ended, else where it started from, and when. */
  get key(): string {
    return this.row.id !== 0 ? `c${this.row.id}` : `open-${this.row.listener_id}-${this.row.started}-${this.row.remote}-${this.index}`
  }

  get open(): boolean {
    return this.row.outcome === 'open'
  }

  get tone(): Tone {
    return OUTCOME_TONE[this.row.outcome] ?? 'neutral'
  }

  get outcomeLabel(): string {
    return OUTCOME_LABEL[this.row.outcome] ?? this.row.outcome
  }

  /** Came through the admin UI's terminal rather than the network. */
  get fromTerminal(): boolean {
    return this.row.via === 'admin'
  }

  get error(): string {
    return this.row.error ?? ''
  }

  /** Started within the last `ms` milliseconds of `now`. */
  within(ms: number, now: number): boolean {
    const t = new Date(this.row.started).getTime()
    return Number.isFinite(t) && now - t <= ms
  }

  static all(rows: Connection[]): ConnectionRecord[] {
    return rows.map((r, i) => new ConnectionRecord(r, i))
  }
}

/** One call of the admin API's log, with what its table asks of it. */
export class ApiCallRecord {
  constructor(readonly row: ApiCall) {}

  /** The token's name when a token made it; '' when signed in. */
  get token(): string {
    return this.row.who.startsWith('token:') ? this.row.who.slice('token:'.length) : ''
  }

  /** "admin", "deploy-bot", or "unknown token". */
  get whoLabel(): string {
    if (!this.row.who.startsWith('token:')) return this.row.who === 'admin' ? 'signed in' : this.row.who
    const t = this.token
    return t === '?' || t === '' ? 'unknown token' : t
  }

  /** The caller's IP address, without the port ("127.0.0.1", "2001:db8::1"); '' when unknown. */
  get ip(): string {
    const r = this.row.remote ?? ''
    const v6 = /^\[(.*)\]:\d+$/.exec(r)
    if (v6 !== null) return v6[1]!
    const i = r.lastIndexOf(':')
    return i > 0 && r.indexOf(':') === i ? r.slice(0, i) : r
  }

  /** Its status by class: 2xx ok, 4xx warn, 5xx error, anything else neutral. */
  get tone(): Tone {
    const s = this.row.status
    if (s >= 200 && s < 300) return 'ok'
    if (s >= 400 && s < 500) return 'warn'
    if (s >= 500) return 'error'
    return 'neutral'
  }
}

/** The `who` an API token's calls are logged under. */
export const tokenWho = (name: string) => `token:${name}`
