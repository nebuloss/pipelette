import { useState } from 'react'
import { api, type Limits } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { serverHref } from '../../route'
import { Card, InlineLink, Note, Stat, StatGrid, Verbatim } from '../../primitives'
import { POLL_MS } from './parts'
import { ProxyCard } from './proxy'
import { ServerSetupCard } from './setup'
import { ApplicationSettingsCard, SetupDialog, type SetupPart } from './setup-dialog'

/**
 * /servers/<id>: the server's overview. Its four choices first (protocol,
 * port, terminal, application), each Change opening it in a dialog saved
 * from there; its application's settings, the same; then its state now;
 * a proxy's reach. While Settings holds unsaved changes, the buttons lead
 * there instead: two edits of one server would undo each other.
 */
export function ServerOverview({
  server,
  accounts,
  settingsDirty,
  onSaved,
}: {
  server: Server
  /** The server's account names, for a setting that names one. */
  accounts: readonly string[]
  /** Settings has unsaved changes. */
  settingsDirty: boolean
  /** Read the server again after a save. */
  onSaved: () => void
}) {
  const catalog = useCatalog()
  const protocol = catalog.extension(KIND.protocol, server.view.proto)
  const [editing, setEditing] = useState<SetupPart | null>(null)
  const edit = settingsDirty ? undefined : setEditing
  return (
    <>
      <ServerSetupCard server={server} onEdit={edit} />
      <ApplicationSettingsCard server={server} onEdit={edit === undefined ? undefined : () => edit('app-settings')} />
      <StatusCard server={server} />
      {protocol?.proxy !== undefined && <ProxyCard server={server} />}
      {editing !== null && (
        <SetupDialog server={server} part={editing} accounts={accounts} onClose={() => setEditing(null)} onSaved={onSaved} />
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

/** Its figures now: connections open, accepted and refused, since when; or why it is not listening. */
function StatusCard({ server: s }: { server: Server }) {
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
        <p className="mt-0 mb-3 text-sm text-on-surface">It should be listening on {s.where}, and is not:</p>
        <Verbatim>{v.error ?? 'not running'}</Verbatim>
        {(denied || inUse) && (
          <p className="mt-3 mb-0 text-sm text-on-surface-variant">
            {denied
              ? 'Ports below 1024 need root or the CAP_NET_BIND_SERVICE capability. Choose a port from 1024 up, or give pipelette the capability.'
              : 'Another program, or another server here, already listens on that port. Choose another port.'} The port is in{' '}
            <InlineLink href={`${serverHref(s.uid, 'settings')}#port`}>Settings</InlineLink>.
          </p>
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
              Partly running: it listens on {s.endpoints.length - down.length} of its {s.endpoints.length} addresses. Not on:
            </p>
            <ul className="m-0 mt-1 list-disc pl-5">
              {down.map((e) => (
                <li key={e.configured}>
                  <span className="font-mono">{e.configured}</span>: {e.error}
                </li>
              ))}
            </ul>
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
