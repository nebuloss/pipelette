/**
 * One tab on a terminal session: GET /api/terminals/<id>/attach, a
 * WebSocket. The session lives in pipelette (TerminalsApi opens it): the
 * socket first gets what it printed lately, then its output; what is typed
 * goes to it. Closing the socket leaves the session running.
 *
 * Out: text frames {"t":"d","d":typed} and {"t":"r","cols","rows"}.
 * In: binary frames, the terminal's output; one text frame
 * {"t":"x","reason"} when the session ends (or this tab fell behind).
 */
export interface TerminalHandlers {
  output: (data: Uint8Array) => void
  /** Detached: why, as the server said, or the socket's close. */
  ended: (reason: string) => void
}

export class TerminalSocket {
  private readonly ws: WebSocket
  private done = false

  constructor(
    sessionId: string,
    private readonly on: TerminalHandlers,
  ) {
    const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:'
    this.ws = new WebSocket(`${scheme}//${location.host}/api/terminals/${encodeURIComponent(sessionId)}/attach`)
    this.ws.binaryType = 'arraybuffer'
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
    this.ws.onclose = (e) => this.end(e.wasClean || e.code === 1000 ? 'connection closed' : 'disconnected from pipelette')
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

  /** Detaches this tab; the session goes on. */
  close() {
    this.done = true
    this.ws.close()
  }
}
