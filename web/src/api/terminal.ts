/**
 * The admin terminal's WebSocket: GET /api/listeners/<id>/terminal, a
 * connection the server makes to one of its own listeners, spoken to with
 * that listener's protocol (telnet negotiation, SSH login and pty...).
 *
 * With `account`, the connection is made already signed in as that account
 * of this listener: SSH logs in without asking, telnet and raw skip their
 * login prompt. Without it, the protocol asks, in the terminal. An account
 * of another listener is refused before the upgrade.
 *
 * Out: text frames {"t":"d","d":typed} and {"t":"r","cols","rows"}.
 * In: binary frames, the terminal's output; one text frame
 * {"t":"x","reason"} when the session ends.
 */
export interface TerminalHandlers {
  output: (data: Uint8Array) => void
  /** The session is over: why, as the server said, or the socket's close. */
  ended: (reason: string) => void
  opened?: () => void
}

export class TerminalSession {
  private readonly ws: WebSocket
  private done = false

  constructor(
    /** The server: its UID or its row number. */
    listenerId: string | number,
    size: { cols: number; rows: number },
    private readonly on: TerminalHandlers,
    /** The account to be signed in as already; none to be asked. */
    account?: number,
  ) {
    const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:'
    const q = new URLSearchParams({ cols: String(size.cols), rows: String(size.rows) })
    if (account !== undefined) q.set('account', String(account))
    this.ws = new WebSocket(`${scheme}//${location.host}/api/listeners/${encodeURIComponent(String(listenerId))}/terminal?${q}`)
    this.ws.binaryType = 'arraybuffer'
    this.ws.onopen = () => on.opened?.()
    this.ws.onmessage = (e) => {
      if (typeof e.data === 'string') {
        try {
          const m = JSON.parse(e.data) as { t?: string; reason?: string }
          if (m.t === 'x') this.end(m.reason ?? 'connection closed')
        } catch {
          /* not ours */
        }
        return
      }
      on.output(new Uint8Array(e.data as ArrayBuffer))
    }
    // A refusal before the upgrade (server off, max_conns, signed out)
    // only shows as a close: the browser hides the HTTP answer.
    this.ws.onclose = (e) =>
      this.end(e.wasClean || e.code === 1000 ? 'connection closed' : 'could not connect: the server may be off or full, the account gone, or the sign-in expired')
  }

  private end(reason: string) {
    if (this.done) return
    this.done = true
    this.on.ended(reason)
  }

  private send(m: object) {
    if (this.ws.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(m))
  }

  type(data: string) {
    this.send({ t: 'd', d: data })
  }

  resize(cols: number, rows: number) {
    this.send({ t: 'r', cols, rows })
  }

  close() {
    this.done = true
    this.ws.close()
  }
}
