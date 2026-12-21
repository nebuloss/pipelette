import type { PortCheck, PortUser, TakenPort } from '../../api/client'

/**
 * What GET /api/ports/check said of an address while it is typed, as the
 * server dialogs tell it: who holds the port, whether that stops it opening,
 * the port to use instead and what is taken near it.
 */
export class PortReport {
  constructor(readonly check: PortCheck) {}

  get port(): number {
    return this.check.port
  }

  /** Taken: an enabled server is on it, or something else on the host holds it. */
  get taken(): boolean {
    return !this.check.free
  }

  /** The enabled servers on it: those it clashes with now. */
  get holders(): PortUser[] {
    return this.check.servers.filter((s) => s.state !== 'disabled')
  }

  /** The servers switched off on it: both cannot run at once. */
  get parked(): PortUser[] {
    return this.check.servers.filter((s) => s.state === 'disabled')
  }

  /** Something outside pipelette's servers listens there. */
  get host(): boolean {
    return this.check.host
  }

  /** Why it cannot be opened though nobody holds it ("permission denied"), or ''. */
  get error(): string {
    return this.check.error ?? ''
  }

  /** The port to offer instead, or null when this one is fine. */
  get suggestion(): number | null {
    return this.check.suggestion !== undefined && this.check.suggestion > 0 ? this.check.suggestion : null
  }

  /** Free, with nothing to say about it. */
  get clear(): boolean {
    return !this.taken && this.parked.length === 0 && this.error === ''
  }

  /** The ports held near it, in order. */
  get nearby(): TakenPort[] {
    return this.check.taken
  }
}
