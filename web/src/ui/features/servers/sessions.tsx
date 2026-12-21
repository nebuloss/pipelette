import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { api } from '../../../api/client'
import type { LiveSession, TerminalView } from '../../../api/types'
import { TerminalSocket, type TerminalHandlers } from '../../../api/terminal'
import { useCatalog } from '../../catalog'
import { LandingDraft, type Account } from '../../domain/account'
import type { Server } from '../../domain/server'
import { DEFAULT_CHARSET, KIND, type Catalog } from '../../domain/catalog'
import { ASK, TerminalLogin } from '../../domain/terminal'
import { ago } from '../../format/time'
import { useAction, useLoader } from '../../hooks'
import { nameItem } from '../../names'
import { absoluteUrl, navigate, serverHref, sessionHref, sessionPopoutHref } from '../../route'
import {
  Actions,
  AddButton,
  Banner,
  Button,
  Card,
  Chip,
  CopyButton,
  ErrorState,
  Freshness,
  ICON,
  IconButton,
  type IconName,
  InlineLink,
  ListRow,
  ListToolbar,
  Loading,
  Modal,
  Muted,
  Select,
  Stack,
  useConfirm,
} from '../../primitives'
import { copyText } from '../../primitives/copy'
import { EmulationSections } from '../emulation'
import { POLL_MS } from './parts'

/** A glyph inside an IconButton. */
function Icon({ name }: { name: IconName }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden className="size-5 fill-current">
      <path d={ICON[name]} />
    </svg>
  )
}

/** Whether an end only lets this tab go, the session going on. */
const isDetached = (reason: string) => /behind|disconnected/.test(reason)

/** How long an ended session's last words stay before its page is left. */
const LEAVE_MS = 1200

/** An admin terminal's TERM unless another is chosen: what it is. */
const TERMINAL_DEFAULT = {
  label: 'xterm-256color (this terminal)',
  hint: 'what the terminal here is; another is announced as chosen',
  value: 'xterm-256color',
}

/** A UUID names an admin terminal; a number, any session. */
const isTerminalId = (id: string) => !/^\d+$/.test(id)

/** The id a session's page and links use: its terminal's if it is one, else its number. */
export const pageIdOf = (s: LiveSession) => (s.terminal !== undefined && s.terminal !== '' ? s.terminal : String(s.id))

/** How a session is named: the trail, its title, the list. */
export function sessionTitle(s: { user?: string; account?: string; remote?: string; terminal?: string; proxy?: string }): string {
  const who = s.user || s.account || ''
  if (s.terminal !== undefined && s.terminal !== '') return who !== '' ? `Admin terminal as ${who}` : 'Admin terminal'
  // A client that came through a proxy server: its address is the one the proxy saw.
  const from = s.proxy !== undefined && s.proxy !== '' ? `${s.remote} through ${s.proxy}` : `${s.remote}`
  return who !== '' ? `${who} from ${from}` : `${from} (not signed in)`
}

/** "Telnet, SSH and HP NS/VT". */
const listOf = (xs: string[]) => (xs.length < 2 ? xs.join('') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`)

const openTab = (href: string) => window.open(href, '_blank', 'noopener')
const popOut = (id: string) => window.open(sessionPopoutHref(id), `pipelette-session-${id}`, 'popup,width=980,height=640')

/**
 * /servers/<uid>/sessions: who is on this server now — clients (PuTTY,
 * ssh…) and the admin terminals opened here — read every few seconds. Each
 * opens on its own page: a client's to watch what it is shown, read only;
 * an admin terminal's to use. "New session" opens an admin terminal.
 */
export function SessionsCard({ server, accounts }: { server: Server; accounts: Account[] | null }) {
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.sessions.of(server.uid, signal), {
    deps: [server.uid],
    every: POLL_MS,
  })
  const catalog = useCatalog()
  const [adding, setAdding] = useState(false)
  const running = server.running
  // The catalog says which protocols the admin terminal opens (server.terminal).
  const terminal = catalog.extension(KIND.protocol, server.view.proto)?.opensTerminal === true
  return (
    <Stack gap={4}>
      <ListToolbar
        action={
          // Only where the admin terminal opens sessions: not offered elsewhere.
          terminal ? (
            <AddButton onClick={() => setAdding(true)} disabled={!running}>
              New session
            </AddButton>
          ) : undefined
        }
      >
        <Freshness updatedAt={updatedAt} refreshing={refreshing} every={POLL_MS} />
      </ListToolbar>
      {adding && <NewSession server={server} accounts={accounts} onClose={() => setAdding(false)} onOpened={() => void reload()} />}
      <Card
        title="Sessions"
        aside={data !== null && <Chip>{`${data.length} live`}</Chip>}
        info={
          <>
            <p>
              Every session open on {server.name} now: the clients' and the admin terminals'. Open one to watch it live, as
              its client sees it; an admin terminal opens to be used, from any number of tabs.
            </p>
            <p>An admin terminal stays open when you leave its page, until it is closed or its connection ends.</p>
            <p>
              From the command line: <span className="font-mono">pipelette sessions list | watch ID | close ID</span>.
            </p>
          </>
        }
      >
        {!terminal && (
          <Muted>
            A {catalog.protocolTitle(server.view.proto)} server carries no terminal session: an admin terminal opens on{' '}
            {listOf(catalog.protocols.filter((p) => p.opensTerminal).map((p) => p.title))} servers only.
          </Muted>
        )}
        {!running && <Muted>The server is not running: it has no sessions.</Muted>}
        {running &&
          (loading && data === null ? (
            <Loading />
          ) : data === null ? (
            <ErrorState message={error} onRetry={() => void reload()} />
          ) : data.length === 0 ? (
            <Muted>Nobody is on {server.name} now.</Muted>
          ) : (
            <Stack gap={2} as="ul">
              {data.map((s) => (
                <SessionRow key={pageIdOf(s)} server={server} session={s} onChanged={() => void reload()} />
              ))}
            </Stack>
          ))}
      </Card>
    </Stack>
  )
}

function SessionRow({ server, session: s, onChanged }: { server: Server; session: LiveSession; onChanged: () => void }) {
  const catalog = useCatalog()
  const confirm = useConfirm()
  const id = pageIdOf(s)
  const href = sessionHref(server.uid, id)
  const admin = s.terminal !== undefined && s.terminal !== ''
  const close = () =>
    void confirm({
      title: 'Close this session?',
      body: <p>{admin ? 'The admin terminal' : `The client at ${s.remote}`} is disconnected from {server.name}.</p>,
      confirmLabel: 'Close session',
      tone: 'danger',
      action: async () => {
        await (s.id !== 0 ? api.sessions.close(s.id) : api.terminals.close(s.terminal!))
        onChanged()
      },
    })
  return (
    <li>
      <ListRow
        href={href}
        title={sessionTitle(s)}
        // Every session here is on this server's protocol: not said on each row.
        subtitle={[
          s.term ? `${s.term}${s.requested_term && s.requested_term !== s.term ? ` (asked ${s.requested_term})` : ''}` : '',
          `${s.cols}×${s.rows}`,
          // Which of its addresses it came in on, when it has several.
          server.addrs.length > 1 && !admin && s.local !== undefined && s.local !== '' ? `on ${s.local}` : '',
          charsetFact(catalog, s),
          `since ${ago(s.started)}`,
          s.id !== 0 ? `#${s.id}` : '',
        ]
          .filter((x) => x !== '')
          .join(' · ')}
        actions={
          <>
            <IconButton label="Open in a new tab" onClick={() => openTab(href)}>
              <Icon name="tab" />
            </IconButton>
            <IconButton label="Open in a window" onClick={() => popOut(id)}>
              <Icon name="open" />
            </IconButton>
            <CopyLinkIcon href={href} />
            <IconButton label="Close the session" tone="error" onClick={close}>
              <Icon name="stop" />
            </IconButton>
          </>
        }
      />
    </li>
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
 * "New session": an admin terminal on this server, signed in as one of its
 * accounts already or asked at login as a client is. Opened, it is in the
 * list; "Open" goes to it at once.
 */
function NewSession({
  server,
  accounts,
  onClose,
  onOpened,
}: {
  server: Server
  accounts: Account[] | null
  onClose: () => void
  onOpened: () => void
}) {
  const catalog = useCatalog()
  const signsIn = catalog.accountType(server.view.proto) !== undefined && !server.loginOff(catalog)
  const login = useMemo(() => (signsIn ? new TerminalLogin(accounts ?? []) : null), [signsIn, accounts])
  const [choice, choose] = useLoginChoice(server.id, login)
  const { pending, error, setError, run } = useAction()
  // Its application: '' for the account's own choice.
  const [landing, setLanding] = useState(() => LandingDraft.of('', undefined, catalog))
  // An IBM display (a 3270 or 5250 terminal type) or '' for a character terminal.
  const displays = server.ibmDisplays(catalog)
  const [device, setDevice] = useState('')
  const ibm = displays.find((d) => d.term === device)

  const open = (go: boolean) => {
    const problems = ibm === undefined ? landing.errors() : []
    if (problems.length > 0) return setError(problems.join(' '))
    void run('open', async () => {
      const wire = landing.toWire()
      const t = await api.terminals.open(server.uid, {
        account: login?.account(choice)?.uid,
        ...(ibm !== undefined
          ? { term: ibm.term, cols: ibm.cols, rows: ibm.rows }
          : {
              ...(landing.backend !== '' ? { backend: landing.backend, backend_options: wire.backend_options } : {}),
              ...(landing.term !== '' ? { term: landing.term } : {}),
            }),
      })
      onClose()
      onOpened()
      if (go) navigate(sessionHref(server.uid, t.id))
    })
  }

  const hint = (() => {
    if (login === null) return 'Opens a session as a client connecting now.'
    const a = login.account(choice)
    if (a !== undefined) return `Signs in as ${a.name} without asking.`
    const ask = `Asks in the terminal, as ${catalog.protocolTitle(server.view.proto)} asks a client.`
    return accounts !== null && accounts.length === 0 ? `No accounts yet. ${ask}` : ask
  })()

  return (
    <Modal title={`New session on ${server.name}`} onClose={onClose} size="lg">
      <form
        onSubmit={(e: FormEvent) => {
          e.preventDefault()
          open(true)
        }}
      >
        <Stack>
          {login !== null && login.accounts.length > 0 && (
            <Select label="Sign in as" value={choice} options={login.options} onChange={choose} />
          )}
          <Muted>{hint}</Muted>
          {displays.length > 0 && (
            <Select
              label="Terminal"
              value={device}
              onChange={setDevice}
              options={[
                { value: '', label: 'Character terminal', hint: "A VT-style terminal (xterm), running this server's application." },
                ...displays.map((d) => ({
                  value: d.term,
                  label: d.term,
                  hint: `${d.title}, ${d.rows}×${d.cols}`,
                  group: `${d.familyTitle} (block mode)`,
                })),
              ]}
            />
          )}
          {ibm !== undefined ? (
            <Banner tone="neutral">
              {`An IBM ${ibm.family} display, ${ibm.rows}×${ibm.cols}, on the forms application: fields are edited here and sent with an action key. `}
              {'Enter: Enter · F1–F12: PF1–PF12 · Shift F1–F12: PF13–PF24 · Ctrl-L: Clear · Ctrl-P then 1, 2, 3: PA1–PA3 · Ctrl-P then S, A: SysReq, Attention · Page Up, Down: Roll Down, Up · Insert: insert mode · Tab, Shift Tab: next, previous field · Ctrl-K: erase to the end of the field.'}
            </Banner>
          ) : (
          <EmulationSections
            catalog={catalog}
            place={{
              proto: server.view.proto,
              none:
                login !== null && login.account(choice) !== undefined
                  ? { label: `${login.account(choice)!.name}'s choice`, hint: "the account's own application" }
                  : { label: "The account's choice", hint: 'the application of the account signed in; the shell for none' },
              termNone: TERMINAL_DEFAULT,
            }}
            draft={landing}
            onChange={setLanding}
            fixed={
              server.forcedBackend !== ''
                ? `${catalog.emulationTitle(server.forcedBackend)}: this server's choice for every session.`
                : undefined
            }
          />
          )}
          {error !== '' && <Banner tone="error">{error}</Banner>}
          <Actions end>
            <Button variant="outlined" onClick={onClose} disabled={pending}>
              Cancel
            </Button>
            <Button variant="tonal" onClick={() => open(false)} disabled={pending}>
              Add to the list
            </Button>
            <Button type="submit" icon="play" busy={pending}>
              Open
            </Button>
          </Actions>
        </Stack>
      </form>
    </Modal>
  )
}

/**
 * The sign-in choice for one server's new sessions, kept in localStorage so
 * the next one starts where the last left off.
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

/** A session's page or window: what it is, and how to connect to it. */
export type SessionTarget = {
  title: string
  status: string
  /** Read-write (an admin terminal) or read only (watching). */
  connect: (on: TerminalHandlers) => TerminalSocket
  readOnly: boolean
  /** To close it. */
  close: () => Promise<void>
}

/** The session the page's id names, read every few seconds: null once gone. */
export function useSessionTarget(id: string) {
  const catalog = useCatalog()
  const terminal = isTerminalId(id)
  const { data, error, loading, reload } = useLoader<TerminalView | LiveSession>(
    (signal) => (terminal ? api.terminals.get(id, signal) : api.sessions.get(id, signal)),
    { deps: [id], every: POLL_MS },
  )
  let target: SessionTarget | null = null
  if (data !== null) {
    if (terminal) {
      const t = data as TerminalView
      target = {
        title: sessionTitle({ account: t.account, terminal: t.id }),
        status: `${t.server} · ${t.account ? `signed in as ${t.account}` : 'account asked in the terminal'} · ${t.term ?? 'xterm-256color'}${t.viewers > 1 ? ` · ${t.viewers} tabs` : ''}`,
        connect: (on) => TerminalSocket.attach(id, on),
        readOnly: false,
        close: () => api.terminals.close(id),
      }
    } else {
      const s = data as LiveSession
      target = {
        title: sessionTitle(s),
        status: `${s.server} · ${catalog.protocolTitle(s.protocol)} · ${s.term ?? '?'} ${s.cols}×${s.rows}`,
        connect: (on) => TerminalSocket.watch(s.id, on),
        readOnly: true,
        close: () => api.sessions.close(s.id),
      }
    }
  }
  return { target, error, loading, reload }
}

/**
 * /servers/<uid>/sessions/<id>: one session, its actions above the
 * terminal, the terminal filling the page, its status under it.
 */
export function SessionPage({ server, id }: { server: Server; id: string }) {
  const { target, error, loading } = useSessionTarget(id)
  const confirm = useConfirm()
  const keyHint = useCatalog().extension(KIND.protocol, server.view.proto)?.terminalHint ?? ''
  const title = target?.title
  useEffect(() => {
    if (title !== undefined) nameItem('terminals', id, title)
  }, [id, title])
  const [round, setRound] = useState(0) // a new connection on Reattach

  if (target === null) {
    if (loading) return <Loading />
    return (
      <Card title="Session">
        <Muted>
          {error !== '' && !/not found|no such/i.test(error) ? `${error}. ` : ''}This session has ended.{' '}
          <InlineLink href={serverHref(server.uid, 'sessions')}>All sessions</InlineLink>
        </Muted>
      </Card>
    )
  }
  const href = sessionHref(server.uid, id)
  const close = () =>
    void confirm({
      title: 'Close this session?',
      body: <p>It is disconnected from {server.name}, for every tab showing it.</p>,
      confirmLabel: 'Close session',
      tone: 'danger',
      action: async () => {
        await target.close()
        navigate(serverHref(server.uid, 'sessions'))
      },
    })
  return (
    // The title says "Admin terminal" already; a client's session is only watched.
    <Card title={target.title} aside={target.readOnly ? <Chip>watching, read only</Chip> : undefined}>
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
          <Button variant="outlined" size="sm" icon="stop" tone="error" onClick={close}>
            Close session
          </Button>
        </div>
        {!target.readOnly && keyHint !== '' && <Muted size="xs">{keyHint}</Muted>}
        <SessionTerminal
          key={`${id}-${round}`}
          target={target}
          onReattach={() => setRound(round + 1)}
          // Ended (^D, exit, closed elsewhere): back to the list.
          onEnded={() =>
            window.setTimeout(() => {
              // Only if still on it: the operator may have gone elsewhere.
              if (location.pathname.endsWith(`/${id}`)) navigate(serverHref(server.uid, 'sessions'))
            }, LEAVE_MS)
          }
        />
      </div>
    </Card>
  )
}

/**
 * A terminal on a session, sized to its box, connected by its WebSocket,
 * with a status line under it. Leaving it lets go; the session goes on.
 */
export function SessionTerminal({
  target,
  onReattach,
  onEnded,
  fill = false,
}: {
  target: SessionTarget
  onReattach: () => void
  /** The session is over (not this tab merely let go): with why. */
  onEnded?: (reason: string) => void
  /** Takes the whole window (the pop-out), rather than the page's room. */
  fill?: boolean
}) {
  const box = useRef<HTMLDivElement>(null)
  const [ended, setEnded] = useState<string | null>(null)
  const [size, setSize] = useState('')
  const live = useRef({ target, onEnded })
  live.current = { target, onEnded }

  useEffect(() => {
    const el = box.current
    if (el === null) return
    const { target } = live.current
    const term = new Terminal({
      // Steady: a blinking cursor in a test terminal only distracts.
      cursorBlink: false,
      disableStdin: target.readOnly,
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
    const socket = target.connect({
      output: (data) => term.write(data),
      ended: (reason) => {
        term.write(`\r\n\x1b[2m[${reason}]\x1b[0m\r\n`)
        setEnded(reason)
        if (!isDetached(reason)) live.current.onEnded?.(reason)
      },
    })
    const typed = term.onData((d) => {
      if (!target.readOnly) socket.type(d)
    })
    const resized = term.onResize(({ cols, rows }) => {
      if (!target.readOnly) socket.resize(cols, rows)
      setSize(`${cols}×${rows}`)
    })
    // Once attached, an admin terminal takes this tab's size: the last tab to
    // attach or be resized sets it. Watching changes nothing.
    const first = target.readOnly ? 0 : window.setTimeout(() => socket.resize(term.cols, term.rows), 300)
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
  }, [])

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
          {target.status}
          {!target.readOnly && size !== '' ? ` · ${size}` : ''}
          {ended !== null ? ` · ${ended}` : ''}
        </Muted>
        {ended !== null && isDetached(ended) && (
          <Button variant="tonal" size="sm" icon="refresh" onClick={onReattach}>
            Reattach
          </Button>
        )}
      </div>
    </div>
  )
}

/**
 * A session's character set, for its row: "ISO-8859-1", with what did not
 * translate ("3 sent as ?, 1 not in the set"); '' for UTF-8 with nothing
 * to say.
 */
function charsetFact(catalog: Catalog, s: LiveSession): string {
  const id = s.charset ?? ''
  const missing = s.charset_missing ?? 0
  const undefinedBytes = s.charset_undefined ?? 0
  if ((id === '' || id === DEFAULT_CHARSET) && missing === 0 && undefinedBytes === 0) return ''
  const counts = [missing > 0 ? `${missing} sent as ?` : '', undefinedBytes > 0 ? `${undefinedBytes} not in the set` : '']
    .filter((x) => x !== '')
    .join(', ')
  return `${catalog.charsetName(id)}${counts !== '' ? ` (${counts})` : ''}`
}
