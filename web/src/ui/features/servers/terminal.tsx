import { useEffect, useMemo, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { TerminalSession } from '../../../api/terminal'
import { useCatalog } from '../../catalog'
import type { Account } from '../../domain/account'
import type { Server } from '../../domain/server'
import { ASK, TerminalLogin } from '../../domain/terminal'
import { terminalPopoutHref } from '../../route'
import { Actions, Button, Card, Muted, Select } from '../../primitives'

/** What a session was opened as: the account to sign in as (its row number), and how the status line says it. */
export type Opened = { account?: number; mode: string }

/**
 * /servers/<uid>/terminal: connecting to the server from the admin UI, to test
 * it without a client. The server opens the connection to itself and speaks
 * its protocol's client (telnet negotiation; SSH's login), so what runs is
 * exactly what a client gets.
 *
 * On a server with accounts, it signs in as the one chosen here, already, or
 * asks at login as PuTTY does. Without accounts (the small services), or with
 * the login prompt off, there is nothing to choose.
 */
export function TerminalCard({ server, accounts }: { server: Server; accounts: Account[] | null }) {
  const catalog = useCatalog()
  const [opened, setOpened] = useState<Opened | null>(null)
  const [round, setRound] = useState(0) // a new session on Reconnect
  const running = server.view.state === 'running'
  const ssh = server.view.proto === 'ssh'

  // Who signs in: null where nobody is chosen (no accounts, login off).
  const signsIn = catalog.accountType(server.view.proto) !== undefined && !server.loginOff(catalog)
  const login = useMemo(() => (signsIn ? new TerminalLogin(accounts ?? []) : null), [signsIn, accounts])
  const [choice, choose] = useLoginChoice(server.id, login)
  const selectable = login !== null && login.accounts.length > 0

  const fixedMode = server.loginOff(catalog) ? `runs as ${server.runsAs(catalog)}` : 'no sign-in'
  const connect = () => {
    setOpened(
      login === null
        ? { mode: fixedMode }
        : { account: login.account(choice)?.id, mode: login.describe(choice) },
    )
    setRound(round + 1)
  }

  const hint = (() => {
    if (login === null) return 'Opens a session as a client connecting now.'
    const a = login.account(choice)
    if (a !== undefined) return `Signs in as ${a.name} without asking.`
    const ask = ssh ? 'Asks for the account name and password in the terminal.' : 'Asks at the login prompt in the terminal.'
    return accounts !== null && accounts.length === 0 ? `No accounts yet. ${ask}` : ask
  })()
  const changed = opened !== null && login !== null && login.account(choice)?.id !== opened.account

  return (
    <Card
      title="Terminal"
      info={
        <>
          <p>
            Connects to this server from here, through its protocol, as a client would: the login, the terminal type
            (xterm-256color) and the window size go through the protocol.
          </p>
          <p>
            Signed in as an account, the server lets the connection in as that account without asking: SSH skips
            &ldquo;login as:&rdquo; and the password, telnet and raw their login prompt.
          </p>
          <p>The connection counts in the server's connections and comes from your browser's address.</p>
        </>
      }
      aside={
        opened !== null ? (
          <Button variant="outlined" size="sm" icon="stop" onClick={() => setOpened(null)}>
            Close
          </Button>
        ) : undefined
      }
    >
      <div className="flex flex-col gap-4">
        {running ? (
          <div className="flex flex-wrap items-center gap-3">
            {selectable && (
              <Select label="Sign in as" value={choice} options={login.options} onChange={choose} width="fixed" />
            )}
            {opened === null ? (
              <Button variant="tonal" icon="play" onClick={connect}>
                Connect
              </Button>
            ) : (
              <Button variant={changed ? 'tonal' : 'outlined'} icon="refresh" onClick={connect}>
                {!changed ? 'Reconnect' : login?.account(choice) !== undefined ? `Reconnect as ${login.account(choice)!.name}` : 'Reconnect, asking at login'}
              </Button>
            )}
            <Button
              variant="text"
              icon="open"
              onClick={() => {
                const account = login === null ? undefined : login.account(choice)?.uid
                window.open(terminalPopoutHref(server.uid, account), `pipelette-terminal-${server.uid}-${account ?? 'ask'}`, 'popup,width=980,height=640')
              }}
            >
              Open in a window
            </Button>
            {opened === null && <Muted>{hint}</Muted>}
          </div>
        ) : (
          <Muted>The server is not running: switch it on to connect.</Muted>
        )}
        {opened !== null && <Session key={round} server={server} opened={opened} onReconnect={connect} />}
      </div>
    </Card>
  )
}

/**
 * The terminal's sign-in choice for one server, kept in localStorage so the
 * next visit starts where the last one left off. A remembered account that is
 * gone falls back to the first one that can log in.
 */
function useLoginChoice(serverId: number, login: TerminalLogin | null): [string, (v: string) => void] {
  const key = `pipelette:terminal-login:${serverId}`
  const [chosen, setChosen] = useState<string | null>(() => {
    try {
      return window.localStorage.getItem(key)
    } catch {
      return null
    }
  })
  const choose = (v: string) => {
    setChosen(v)
    try {
      window.localStorage.setItem(key, v)
    } catch {
      // Private mode: the choice holds until the page is left.
    }
  }
  return [login === null ? ASK : login.pick(chosen), choose]
}

/** One session: the terminal, sized to its box, its WebSocket, and a status line. */
export function Session({
  server,
  opened,
  onReconnect,
  fill = false,
}: {
  server: Server
  opened: Opened
  onReconnect: () => void
  /** Takes the whole window (the pop-out), rather than the page's room. */
  fill?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const [ended, setEnded] = useState<string | null>(null)
  const [size, setSize] = useState('')

  useEffect(() => {
    const el = box.current
    if (el === null) return
    const term = new Terminal({
      // Steady: a blinking cursor in a test terminal only distracts.
      cursorBlink: false,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 14,
      scrollback: 5000,
      theme: { background: '#111318' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    fit.fit()
    setSize(`${term.cols}×${term.rows}`)
    const session = new TerminalSession(
      server.uid,
      { cols: term.cols, rows: term.rows },
      {
        output: (data) => term.write(data),
        ended: (reason) => {
          term.write(`\r\n\x1b[2m[${reason}]\x1b[0m\r\n`)
          setEnded(reason)
        },
      },
      opened.account,
    )
    const typed = term.onData((d) => session.type(d))
    const resized = term.onResize(({ cols, rows }) => {
      session.resize(cols, rows)
      setSize(`${cols}×${rows}`)
    })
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
    // A session is one connection: a new account is a new session (keyed by the card).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [server.uid])

  return (
    <div className={`flex flex-col gap-2 ${fill ? 'h-dvh p-2' : ''}`}>
      {/* The page is the terminal's: as tall as the window leaves it, never
          less than a classic 24 rows. */}
      {/* The padding is the wrapper's: xterm's fit measures its own box
          whole, padding included, and a padded box lost the last row. */}
      <div className={`${fill ? 'min-h-0 flex-1' : 'h-[calc(100dvh-24rem)] min-h-[26rem] rounded-lg'} bg-[#111318] p-2`}>
        <div ref={box} className="h-full w-full overflow-hidden" />
      </div>
      <Actions>
        <Muted>
          {opened.mode} · xterm-256color{size !== '' ? ` ${size}` : ''}
          {ended !== null ? ` · session ended: ${ended}` : ''}
        </Muted>
        {ended !== null && (
          <Button variant="tonal" size="sm" icon="refresh" onClick={onReconnect}>
            Reconnect
          </Button>
        )}
      </Actions>
    </div>
  )
}
