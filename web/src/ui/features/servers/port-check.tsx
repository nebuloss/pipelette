import { Fragment, useEffect, useState } from 'react'
import { api, type PortUser } from '../../../api/client'
import type { Address } from '../../domain/address'
import { PortReport } from '../../domain/port'
import { serverHref } from '../../route'
import { useSession } from '../../session'
import { AppLink, Button, Note } from '../../primitives'

/** How long typing pauses before the port is checked. */
const CHECK_DELAY_MS = 300

/**
 * Checks an address as it is typed (GET /api/ports/check), once typing
 * pauses: null until the answer for this very address is in, so an answer
 * to what was typed before is never shown. `server` is the one being edited,
 * whose own port is not taken; `proto` where a suggestion starts for a port
 * below 1024.
 */
export function usePortCheck(addr: Address, server: string | undefined, proto: string): PortReport | null {
  const session = useSession()
  const wanted = addr.problem() === '' ? addr.toString() : ''
  const key = `${wanted}|${server ?? ''}|${proto}`
  const [got, setGot] = useState<{ key: string; report: PortReport } | null>(null)

  useEffect(() => {
    if (wanted === '') return
    const ctl = new AbortController()
    const timer = window.setTimeout(() => {
      api.servers.checkPort(wanted, { server, proto }, ctl.signal).then(
        (check) => setGot({ key, report: new PortReport(check) }),
        (err: unknown) => {
          // A failed check says nothing: Save still checks.
          if (!ctl.signal.aborted) session.report(err)
        },
      )
    }, CHECK_DELAY_MS)
    return () => {
      window.clearTimeout(timer)
      ctl.abort()
    }
  }, [key, wanted, server, proto, session])

  return got !== null && got.key === key ? got.report : null
}

/**
 * What the check found, under the port field: taken (by which server, with a
 * link, or by another program), switched-off servers on it, a reason it
 * cannot open; each with a "Use <port>" that types a free one in. Then, in
 * small print, the ports taken near it. `own` hides "free" for the port the
 * server is saved on.
 */
export function PortStatus({ report, onUse, own = false }: { report: PortReport | null; onUse: (port: string) => void; own?: boolean }) {
  if (report === null) return null
  const r = report
  const use =
    r.suggestion !== null ? (
      <Button size="sm" variant="outlined" onClick={() => onUse(String(r.suggestion))}>
        Use {r.suggestion}
      </Button>
    ) : null

  let note = null
  if (r.taken) {
    note = (
      <Note tone="warn">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <p className="min-w-0 flex-1">
            Port {r.port} is already used
            {r.holders.length > 0 && (
              <>
                {' '}
                by <Servers list={r.holders} />
              </>
            )}
            {r.holders.length > 0 && r.host && ' and'}
            {r.host && ' by another program on this machine'}.{' '}
            {r.suggestion !== null ? `${r.suggestion} is free.` : 'No free port found near it.'}
          </p>
          {use}
        </div>
      </Note>
    )
  } else if (r.parked.length > 0 || r.error !== '') {
    note = (
      <Note tone={r.error !== '' ? 'warn' : 'info'}>
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <p className="min-w-0 flex-1">
            {r.error !== '' && <>Port {r.port} cannot be opened here now: {r.error}. </>}
            {r.parked.length > 0 && (
              <>
                {r.error === '' ? `Port ${r.port}` : 'It'} is also set for <Servers list={r.parked} />, switched off: both
                cannot run at once.{' '}
              </>
            )}
            {r.suggestion !== null && `${r.suggestion} is free.`}
          </p>
          {use}
        </div>
      </Note>
    )
  }

  const nearby = r.nearby
  return (
    <>
      {note}
      {(nearby.length > 0 || (r.clear && !own)) && (
        <p className="m-0 -mt-2 px-1 text-xs text-on-surface-variant">
          {r.clear && !own && `Port ${r.port} is free. `}
          {nearby.length > 0 && (
            <>
              Taken near it:{' '}
              {nearby.map((t, i) => (
                <Fragment key={t.port}>
                  {i > 0 && ', '}
                  <span className="font-mono">{t.port}</span>{' '}
                  {t.server !== undefined && t.uid !== undefined ? (
                    <>
                      (<AppLink href={serverHref(t.uid)}>{t.server}</AppLink>)
                    </>
                  ) : (
                    '(another program)'
                  )}
                </Fragment>
              ))}
              .
            </>
          )}
        </p>
      )}
    </>
  )
}

/** Servers by name, each a link to its page; "a, b and c". */
function Servers({ list }: { list: PortUser[] }) {
  return (
    <>
      {list.map((s, i) => (
        <Fragment key={s.id}>
          {i > 0 && (i === list.length - 1 ? ' and ' : ', ')}
          <AppLink href={serverHref(s.uid)}>{s.name}</AppLink>
          {s.state === 'failed' && ' (enabled, not running)'}
        </Fragment>
      ))}
    </>
  )
}
