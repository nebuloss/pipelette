import { useEffect, useState } from 'react'
import { api, type Limits } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { Button, Card, Note, Stat, StatGrid, Verbatim } from '../../primitives'
import { POLL_MS } from './parts'
import { ProxyCard } from './proxy'
import { ChangeProtocolDialog } from './change-protocol'
import { CHANGE_PROTOCOL, ServerSetupCard } from './setup'
import { ApplicationSettingsCard, ServerCard, SetupDialog, partOfHash, type SetupPart } from './setup-dialog'

/**
 * /servers/<id>: the server's overview, where everything it has is
 * changed, each part from its card in a dialog saved from there. Its
 * choices first (protocol, bindings, and where its connections are
 * terminal sessions terminal and application), then its application's
 * settings (same condition), then the server itself (its connection, and
 * removing it); then its state now, and a proxy's reach. Only what its
 * protocol has is shown, as the catalog's metadata says. Its name and its
 * switch are in the page's header.
 *
 * A link may name a dialog (/servers/<id>#bindings, or a Settings page's
 * old anchor, #port): it opens on arrival, and the hash goes when it is
 * closed.
 */
export function ServerOverview({
  server,
  accounts,
  onSaved,
}: {
  server: Server
  /** The server's account names, for a setting that names one. */
  accounts: readonly string[]
  /** Read the server again after a save. */
  onSaved: () => void
}) {
  const catalog = useCatalog()
  const protocol = catalog.extension(KIND.protocol, server.view.proto)
  const [editing, setEditing] = useState<SetupPart | null>(() => partOfHash(window.location.hash))
  // A link followed while the Overview is open (navigate, back and forward).
  useEffect(() => {
    const onPop = () => {
      const part = partOfHash(window.location.hash)
      if (part !== null) setEditing(part)
    }
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const close = () => {
    setEditing(null)
    const { pathname, search, hash } = window.location
    if (hash !== '') window.history.replaceState(null, '', pathname + search)
  }
  return (
    <>
      <ServerSetupCard server={server} onEdit={setEditing} />
      <ApplicationSettingsCard server={server} onEdit={() => setEditing('app-settings')} />
      <ServerCard server={server} onEdit={() => setEditing('connection')} />
      <StatusCard server={server} onBindings={() => setEditing('bindings')} />
      {protocol?.proxy !== undefined && <ProxyCard server={server} />}
      {editing === CHANGE_PROTOCOL && <ChangeProtocolDialog server={server} onClose={close} onSaved={onSaved} />}
      {editing !== null && editing !== CHANGE_PROTOCOL && (
        <SetupDialog server={server} part={editing} accounts={accounts} onClose={close} onSaved={onSaved} />
      )}
    </>
  )
}

/**
 * "of 10 (this server) · 256 all servers", or "limit 256 (all servers)":
 * the limits its open connections count against. Every server's together
 * have the global one (Settings, Limits); its own, if it has one, too.
 */
function limitsHint(own: number | undefined, limits: Limits | null): string {
  const all = limits === null ? '' : `${limits.max_conns} all servers (${limits.conns} open)`
  if (own !== undefined && own > 0) return all === '' ? `of ${own} (this server)` : `of ${own} (this server) · ${all}`
  return limits === null ? 'no limit of its own' : `limit ${limits.max_conns} (all servers, ${limits.conns} open)`
}

/**
 * Its figures now: connections open, accepted and refused, since when; or
 * why it is not listening, with the bindings dialog a click away.
 */
function StatusCard({ server: s, onBindings }: { server: Server; onBindings: () => void }) {
  const v = s.view
  // The global limit and every server's open connections, live.
  const limits = useLoader((signal) => api.status.limits(signal), { every: POLL_MS })
  if (v.state === 'disabled') {
    return (
      <Card title="Status">
        <p className="m-0 text-sm text-on-surface-variant">
          Switched off: kept with its settings, but not listening. The switch above opens it.
        </p>
      </Card>
    )
  }
  if (v.state === 'failed') {
    const denied = /permission denied/i.test(v.error ?? '')
    const inUse = /address already in use/i.test(v.error ?? '')
    return (
      <Card title="Status">
        <p className="mt-0 mb-3 text-sm text-on-surface">It should be listening ({s.where}), and is not:</p>
        <Verbatim>{v.error ?? 'not running'}</Verbatim>
        {(denied || inUse) && (
          <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1">
            <p className="m-0 min-w-0 flex-1 text-sm text-on-surface-variant">
              {denied
                ? 'Ports below 1024 need root or the CAP_NET_BIND_SERVICE capability. Choose a port from 1024 up, or give pipelette the capability.'
                : 'Another program, or another server here, already listens on that port. Choose another port.'}
            </p>
            <Button variant="outlined" size="sm" onClick={onBindings}>
              Change the bindings
            </Button>
          </div>
        )}
      </Card>
    )
  }
  const down = s.endpoints.filter((e) => e.error !== '')
  return (
    <Card title="Status">
      {v.state === 'partial' && (
        <div className="mb-4">
          <Note tone="warn">
            <p className="m-0">
              Partly running: it listens on {s.endpoints.length - down.length} of its {s.endpoints.length} bindings. Not on:
            </p>
            <ul className="m-0 mt-1 list-disc pl-5">
              {down.map((e) => (
                <li key={e.configured}>
                  binding <span className="font-mono">{e.address.label}</span>: {e.error}
                </li>
              ))}
            </ul>
            <div className="mt-2">
              <Button variant="text" size="sm" onClick={onBindings}>
                Change the bindings
              </Button>
            </div>
          </Note>
        </div>
      )}
      <StatGrid columns={4}>
        <Stat label="Open" value={v.conns} hint={limitsHint(v.max_conns, limits.data)} dense />
        <Stat label="Accepted" value={v.total} hint="since it started" dense />
        <Stat label="Refused" value={v.refused} hint="over the limit" tone={v.refused > 0 ? 'warn' : undefined} dense />
        <Stat label="Started" value={sinceTime(v.since)} hint={sinceDay(v.since)} dense />
      </StatGrid>
    </Card>
  )
}

/** "14:02:05": when it started, its time. */
function sinceTime(iso: string | undefined): string {
  const d = parsed(iso)
  return d === undefined ? '' : d.toLocaleTimeString()
}

/** "today", or the day it started. */
function sinceDay(iso: string | undefined): string {
  const d = parsed(iso)
  if (d === undefined) return ''
  return new Date().toDateString() === d.toDateString() ? 'today' : d.toLocaleDateString()
}

function parsed(iso: string | undefined): Date | undefined {
  if (iso === undefined || iso === '') return undefined
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? undefined : d
}
