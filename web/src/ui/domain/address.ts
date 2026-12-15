/**
 * A listening address as Go writes it (net.JoinHostPort): "host:port", the
 * host empty for every interface and bracketed when it is IPv6 — ":2222",
 * "127.0.0.1:5000", "[::1]:23".
 */
export class Address {
  constructor(
    /** Empty: every interface. */
    readonly host: string,
    readonly port: string,
  ) {}

  /** Splits at the last colon; brackets come off an IPv6 host. */
  static parse(addr: string): Address {
    const a = addr.trim()
    const at = a.lastIndexOf(':')
    if (at < 0) return new Address(a, '')
    let host = a.slice(0, at)
    if (host.startsWith('[') && host.endsWith(']')) host = host.slice(1, -1)
    return new Address(host, a.slice(at + 1))
  }

  get allInterfaces(): boolean {
    return this.host === '' || this.host === '0.0.0.0' || this.host === '::'
  }

  /** The port as a number, or NaN when it is not one. */
  get portNumber(): number {
    return /^\d+$/.test(this.port) ? Number(this.port) : NaN
  }

  /** Why it cannot be listened on as typed, or '' when it can. */
  problem(): string {
    const p = this.portNumber
    if (this.port.trim() === '') return 'A port is required.'
    if (Number.isNaN(p) || p < 0 || p > 65535) return 'The port is a number from 0 to 65535.'
    if (/\s/.test(this.host)) return 'The host has no spaces.'
    return ''
  }

  /** Below 1024, binding needs privileges pipelette may not have. */
  get privileged(): boolean {
    const p = this.portNumber
    return !Number.isNaN(p) && p > 0 && p < 1024
  }

  toString(): string {
    const host = this.host.trim()
    const h = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
    return `${h}:${this.port.trim()}`
  }

  /** Bound to the loopback interface only: reachable from this machine alone. */
  get loopback(): boolean {
    const h = this.host.toLowerCase()
    return h === 'localhost' || h === '::1' || /^127\./.test(h)
  }

  /**
   * The interface, as a person reads it: "All interfaces" (IPv4 and IPv6),
   * "All IPv4 interfaces", "Loopback only", or the address itself; with a
   * line saying what it means.
   */
  get interfaceLabel(): { title: string; hint: string } {
    if (this.host === '' || this.host === '::') return { title: 'All interfaces', hint: 'IPv4 and IPv6' }
    if (this.host === '0.0.0.0') return { title: 'All IPv4 interfaces', hint: 'not IPv6' }
    if (this.loopback) return { title: 'Loopback only', hint: `${this.host}: this machine alone` }
    return { title: this.host, hint: 'this address only' }
  }

  /** How the screens print it: "all interfaces, port 23". */
  describe(): string {
    return this.allInterfaces ? `port ${this.port}` : this.toString()
  }
}
