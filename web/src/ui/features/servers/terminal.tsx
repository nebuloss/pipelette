import { useEffect, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { TerminalSession } from '../../../api/terminal'
import type { Server } from '../../domain/server'
import { Actions, Button, Card, Muted } from '../../primitives'

/**
 * Connecting to the server from the admin UI, to test it without a client:
 * the server opens the connection to itself and speaks its protocol's
 * client (telnet negotiation; SSH asks "login as:" and the password here,
 * as PuTTY does), so what runs is exactly what a client gets.
 */
export function TerminalCard({ server }: { server: Server }) {
  const [open, setOpen] = useState(false)
  const [round, setRound] = useState(0) // a new session on Reconnect
  const running = server.view.state === 'running'

  return (
    <Card
      title="Terminal"
      info={
        <>
          <p>
            Connects to this server from here, through its protocol, as a client would: the login, the terminal type
            (xterm-256color) and the window size go through the protocol.
          </p>
          <p>The connection counts in the server's connections and comes from your browser's address.</p>
        </>
      }
      aside={
        open ? (
          <Button variant="outlined" size="sm" icon="stop" onClick={() => setOpen(false)}>
            Close
          </Button>
        ) : undefined
      }
    >
      {open ? (
        <Session key={round} server={server} onReconnect={() => setRound(round + 1)} />
      ) : running ? (
        <Actions>
          <Button variant="tonal" icon="play" onClick={() => setOpen(true)}>
            Connect
          </Button>
          <Muted>
            {server.view.proto === 'ssh'
              ? 'Asks for the account name and password in the terminal.'
              : 'Opens a session as a client connecting now.'}
          </Muted>
        </Actions>
      ) : (
        <Muted>The server is not running: switch it on to connect.</Muted>
      )}
    </Card>
  )
}

/** One session: the terminal, sized to its box, and its WebSocket. */
function Session({ server, onReconnect }: { server: Server; onReconnect: () => void }) {
  const box = useRef<HTMLDivElement>(null)
  const [ended, setEnded] = useState<string | null>(null)

  useEffect(() => {
    const el = box.current
    if (el === null) return
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 14,
      scrollback: 5000,
      theme: { background: '#111318' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    fit.fit()
    const session = new TerminalSession(server.id, { cols: term.cols, rows: term.rows }, {
      output: (data) => term.write(data),
      ended: (reason) => {
        term.write(`\r\n\x1b[2m[${reason}]\x1b[0m\r\n`)
        setEnded(reason)
      },
    })
    const typed = term.onData((d) => session.type(d))
    const resized = term.onResize(({ cols, rows }) => session.resize(cols, rows))
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(el)
    term.focus()
    return () => {
      observer.disconnect()
      typed.dispose()
      resized.dispose()
      session.close()
      term.dispose()
    }
  }, [server.id])

  return (
    <div className="flex flex-col gap-3">
      <div ref={box} className="h-[28rem] overflow-hidden rounded-lg bg-[#111318] p-2" />
      {ended !== null && (
        <Actions>
          <Button variant="tonal" icon="refresh" onClick={onReconnect}>
            Reconnect
          </Button>
          <Muted>Session ended: {ended}.</Muted>
        </Actions>
      )}
    </div>
  )
}
