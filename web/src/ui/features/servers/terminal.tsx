import { useEffect, useMemo, useRef, useState } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { api } from '../../../api/client'
import type { TerminalView } from '../../../api/types'
import { TerminalSocket } from '../../../api/terminal'
import { useCatalog } from '../../catalog'
import type { Account } from '../../domain/account'
import type { Server } from '../../domain/server'
import { ASK, TerminalLogin } from '../../domain/terminal'
import { ago } from '../../format/time'
import { useAction, useLoader } from '../../hooks'
import { nameItem } from '../../names'
import { absoluteUrl, navigate, serverHref, terminalHref, terminalPopoutHref } from '../../route'
import {
  Button,
  Card,
  Chip,
  CopyButton,
  Empty,
  ErrorBanner,
  ErrorState,
  Freshness,
  ICON,
  IconButton,
  type IconName,
  InlineLink,
  Loading,
  Muted,
  Select,
  Table,
  Td,
  Tr,
  useConfirm,
} from '../../primitives'
import { copyText } from '../../primitives/copy'
import { POLL_MS } from './parts'

/** A glyph inside an IconButton. */
function Icon({ name }: { name: IconName }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden className="size-5 fill-current">
      <path d={ICON[name]} />
    </svg>
  )
}

/** How a session is named: in the trail, its title, the list. */
export function sessionLabel(t: TerminalView): string {
  return t.account !== undefined && t.account !== '' ? `Session as ${t.account}` : 'Session (asked at login)'
}

const live = (t: TerminalView) => t.ended === undefined || t.ended === ''

/** Opens a page in a new browser tab. */
const openTab = (href: string) => window.open(href, '_blank', 'noopener')

/** Opens a session alone in a window of its own. */
const popOut = (id: string) => window.open(terminalPopoutHref(id), `pipelette-terminal-${id}`, 'popup,width=980,height=640')

/**
 * /servers/<uid>/terminal: the terminal sessions opened on this server from
 * the admin UI, and opening one. A session is pipelette's, not the tab's: it
 * runs on when the page is left, and any number of tabs or windows attach to
 * it. The server opens the connection to itself and speaks its protocol's
 * client (telnet negotiation; SSH's login), so what runs is exactly what a
 * client gets.
 */
export function TerminalsCard({ server, accounts }: { server: Server; accounts: Account[] | null }) {
  const catalog = useCatalog()
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.terminals.of(server.uid, signal), {
    deps: [server.uid],
    every: POLL_MS,
  })
  const running = server.view.state === 'running'
  const ssh = server.view.proto === 'ssh'

  // Who signs in: null where nobody is chosen (no accounts, login off).
  const signsIn = catalog.accountType(server.view.proto) !== undefined && !server.loginOff(catalog)
  const login = useMemo(() => (signsIn ? new TerminalLogin(accounts ?? []) : null), [signsIn, accounts])
  const [choice, choose] = useLoginChoice(server.id, login)
  const selectable = login !== null && login.accounts.length > 0
  const { busy, error: openError, run } = useAction()

  const open = (where: 'here' | 'tab') => {
    // A tab opened before the call, so the browser does not take it for a pop-up.
    const tab = where === 'tab' ? window.open('', '_blank') : null
    void run(where, async () => {
      try {
        const t = await api.terminals.open(server.uid, { account: login?.account(choice)?.uid })
        const href = terminalHref(server.uid, t.id)
        if (tab !== null) {
          tab.location.href = href
          void reload()
        } else navigate(href)
      } catch (err) {
        tab?.close()
        throw err
      }
    })
  }

  const hint = (() => {
    if (login === null) return 'Opens a session as a client connecting now.'
    const a = login.account(choice)
    if (a !== undefined) return `Signs in as ${a.name} without asking.`
    const ask = ssh ? 'Asks for the account name and password in the terminal.' : 'Asks at the login prompt in the terminal.'
    return accounts !== null && accounts.length === 0 ? `No accounts yet. ${ask}` : ask
  })()

  return (
    <div className="flex flex-col gap-6">
      <Card
        title="New session"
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
            <p>
              A session stays open when you leave its page, until it is closed or its connection ends; several tabs can show
              it at once. It counts in the server's connections and comes from your browser's address.
            </p>
          </>
        }
      >
        {running ? (
          <div className="flex flex-col gap-3">
            <div className="flex flex-wrap items-center gap-3">
              {selectable && <Select label="Sign in as" value={choice} options={login.options} onChange={choose} width="fixed" />}
              <Button variant="tonal" icon="play" busy={busy === 'here'} disabled={busy !== ''} onClick={() => open('here')}>
                Open session
              </Button>
              <Button variant="text" icon="tab" busy={busy === 'tab'} disabled={busy !== ''} onClick={() => open('tab')}>
                In a new tab
              </Button>
            </div>
            <Muted>{hint}</Muted>
            <ErrorBanner error={openError} />
          </div>
        ) : (
          <Muted>The server is not running: switch it on to open a session.</Muted>
        )}
      </Card>

      <Card title="Sessions" aside={<Freshness updatedAt={updatedAt} refreshing={refreshing} every={POLL_MS} />}>
        {loading && data === null ? (
          <Loading />
        ) : data === null ? (
          <ErrorState message={error} onRetry={() => void reload()} />
        ) : data.length === 0 ? (
          <Empty>No session open on {server.name}.</Empty>
        ) : (
          <SessionsTable server={server} sessions={data} onChanged={() => void reload()} />
        )}
      </Card>
    </div>
  )
}

function SessionsTable({ server, sessions, onChanged }: { server: Server; sessions: TerminalView[]; onChanged: () => void }) {
  const confirm = useConfirm()
  const close = (t: TerminalView) =>
    live(t)
      ? void confirm({
          title: 'Close this session?',
          body: <p>Its connection to {server.name} ends, for every tab showing it.</p>,
          confirmLabel: 'Close session',
          tone: 'danger',
          action: async () => {
            await api.terminals.close(t.id)
            onChanged()
          },
        })
      : void api.terminals.close(t.id).then(onChanged, onChanged)
  return (
    <Table head={['Session', 'State', 'Started', { label: 'Tabs', align: 'end' }, '']}>
      {sessions.map((t) => {
        const href = terminalHref(server.uid, t.id)
        return (
          <Tr key={t.id} onClick={() => navigate(href)}>
            <Td>{sessionLabel(t)}</Td>
            <Td nowrap>{live(t) ? <Chip tone="ok">open</Chip> : <Chip>ended: {t.reason}</Chip>}</Td>
            <Td muted nowrap>
              {ago(t.started)}
            </Td>
            <Td nums align="end">
              {t.viewers}
            </Td>
            <Td align="end" nowrap>
              <div className="flex justify-end gap-1">
                <IconButton label="Open in a new tab" onClick={() => openTab(href)}>
                  <Icon name="tab" />
                </IconButton>
                <CopyLinkIcon href={href} />
                <IconButton label={live(t) ? 'Close the session' : 'Remove from the list'} tone="error" onClick={() => close(t)}>
                  <Icon name={live(t) ? 'stop' : 'delete'} />
                </IconButton>
              </div>
            </Td>
          </Tr>
        )
      })}
    </Table>
  )
}

/** Copies a page's whole URL, as an icon in a row. */
function CopyLinkIcon({ href }: { href: string }) {
  const [state, setState] = useState<'' | 'done' | 'failed'>('')
  return (
    <IconButton
      label={state === 'done' ? 'Copied' : state === 'failed' ? 'No clipboard here: open it and copy the address' : 'Copy link'}
      onClick={() =>
        void copyText(absoluteUrl(href)).then((ok) => {
          setState(ok ? 'done' : 'failed')
          window.setTimeout(() => setState(''), 1500)
        })
      }
    >
      <Icon name={state === 'done' ? 'done' : 'link'} />
    </IconButton>
  )
}

/**
 * /servers/<uid>/terminal/<session-id>: one session, its actions above the
 * terminal, the terminal filling the page, its status under it.
 */
export function TerminalSessionPage({ server, id }: { server: Server; id: string }) {
  const { data, error, loading, reload } = useLoader((signal) => api.terminals.get(id, signal), { deps: [id], every: POLL_MS })
  const confirm = useConfirm()
  const label = data !== null ? sessionLabel(data) : undefined
  useEffect(() => {
    if (label !== undefined) nameItem('terminals', id, label)
  }, [id, label])
  const [attach, setAttach] = useState(0) // a new tab on Reattach

  if (data === null) {
    if (loading) return <Loading />
    return (
      <Card title="Session">
        <ErrorBanner error={error} />
        <Muted>
          No such session: it was closed, or ended a while ago.{' '}
          <InlineLink href={serverHref(server.uid, 'terminal')}>All sessions</InlineLink>
        </Muted>
      </Card>
    )
  }
  const href = terminalHref(server.uid, id)
  const close = () =>
    void confirm({
      title: 'Close this session?',
      body: <p>Its connection to {server.name} ends, for every tab showing it.</p>,
      confirmLabel: 'Close session',
      tone: 'danger',
      action: async () => {
        await api.terminals.close(id)
        void reload()
      },
    })
  return (
    <Card title={sessionLabel(data)} aside={live(data) ? <Chip tone="ok">open</Chip> : <Chip>ended</Chip>}>
      <div className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="text" size="sm" icon="tab" onClick={() => openTab(href)}>
            Open in a new tab
          </Button>
          <Button variant="text" size="sm" icon="open" onClick={() => popOut(id)}>
            Open in a window
          </Button>
          <CopyButton value={absoluteUrl(href)} label="Copy link" />
          <span className="flex-1" />
          {live(data) ? (
            <Button variant="outlined" size="sm" icon="stop" tone="error" onClick={close}>
              Close session
            </Button>
          ) : (
            <Button variant="tonal" size="sm" icon="play" onClick={() => navigate(serverHref(server.uid, 'terminal'))}>
              New session
            </Button>
          )}
        </div>
        <SessionTerminal key={attach} session={data} onReattach={() => setAttach(attach + 1)} onEnded={() => void reload()} />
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

/**
 * One tab on a session: the terminal, sized to its box, attached by its
 * WebSocket, and a status line under it. Leaving it detaches; the session
 * goes on.
 */
export function SessionTerminal({
  session,
  onReattach,
  onEnded,
  fill = false,
}: {
  session: TerminalView
  onReattach: () => void
  onEnded?: () => void
  /** Takes the whole window (the pop-out), rather than the page's room. */
  fill?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const [ended, setEnded] = useState<string | null>(null)
  const [size, setSize] = useState('')
  const endedRef = useRef(onEnded)
  endedRef.current = onEnded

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
    const socket = new TerminalSocket(session.id, {
      output: (data) => term.write(data),
      ended: (reason) => {
        term.write(`\r\n\x1b[2m[${reason}]\x1b[0m\r\n`)
        setEnded(reason)
        endedRef.current?.()
      },
    })
    const typed = term.onData((d) => socket.type(d))
    const resized = term.onResize(({ cols, rows }) => {
      socket.resize(cols, rows)
      setSize(`${cols}×${rows}`)
    })
    // Once attached, the session takes this tab's size: the last tab to
    // attach or be resized sets it.
    const first = window.setTimeout(() => socket.resize(term.cols, term.rows), 300)
    const observer = new ResizeObserver(() => fit.fit())
    observer.observe(el)
    term.focus()
    return () => {
      window.clearTimeout(first)
      observer.disconnect()
      typed.dispose()
      resized.dispose()
      socket.close()
      term.dispose()
    }
  }, [session.id])

  const mode = session.account !== undefined && session.account !== '' ? `signed in as ${session.account}` : 'asked at login'
  const sessionEnded = !live(session)
  return (
    <div className={`flex min-h-0 flex-col gap-2 ${fill ? 'h-dvh p-2' : ''}`}>
      {/* The page is the terminal's: as tall as the window leaves it, never
          less than a classic 24 rows. The padding is the wrapper's: xterm's
          fit measures its own box whole, padding included. */}
      <div className={`${fill ? 'min-h-0 flex-1' : 'h-[calc(100dvh-22rem)] min-h-[26rem]'} rounded-lg bg-[#111318] p-2`}>
        <div ref={box} className="h-full w-full overflow-hidden" />
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 px-1">
        <Muted size="xs">
          {session.server} · {mode} · xterm-256color{size !== '' ? ` ${size}` : ''}
          {session.viewers > 1 ? ` · ${session.viewers} tabs attached` : ''}
          {ended !== null ? ` · ${sessionEnded ? 'session ended' : 'detached'}: ${ended}` : ''}
        </Muted>
        {ended !== null && !sessionEnded && (
          <Button variant="tonal" size="sm" icon="refresh" onClick={onReattach}>
            Reattach
          </Button>
        )}
      </div>
    </div>
  )
}
