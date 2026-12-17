import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { serverHref } from '../../route'
import { Card, InlineLink, Stat, StatGrid, Verbatim } from '../../primitives'
import { ServerEmulationCard } from './emulation'
import { ProxyCard } from './proxy'

/**
 * /servers/<id>: the server's overview. Its state now, and the emulation
 * its sessions get, changed in the emulation settings dialog; its address
 * and connection settings are on Settings, its accounts and terminal on
 * pages of their own.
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
  // Echo, FTP, a proxy: their connections are no terminal sessions, and
  // have no emulation to show or change. One not built in may still.
  const protocol = catalog.extension(KIND.protocol, server.view.proto)
  return (
    <>
      <StatusCard server={server} />
      {protocol?.proxy !== undefined && <ProxyCard server={server} />}
      {(protocol === undefined || protocol.runsEmulation) && (
        <ServerEmulationCard server={server} accounts={accounts} onSaved={onSaved} />
      )}
    </>
  )
}

/**
 * Where it is served, in every state: its port, its interface and its
 * transport, from the address bound while it runs, else the one configured.
 */
function Endpoint({ server: s }: { server: Server }) {
  const e = s.endpoint
  const itf = e.address.interfaceLabel
  const where = e.live ? 'bound' : 'configured'
  return (
    <StatGrid columns={3}>
      <Stat label="Port" value={<span className="font-mono">{e.address.port}</span>} hint={where} dense />
      <Stat label="Interface" value={<span className="text-base">{itf.title}</span>} hint={itf.hint} dense />
      <Stat label="Transport" value={<span className="text-base">{e.transport}</span>} hint={e.transport === 'TLS' ? 'encrypted' : e.transport === 'TCP' ? 'clear text' : ''} dense />
    </StatGrid>
  )
}

/** Its figures now: connections open, accepted and refused, since when; or why it is not listening. */
function StatusCard({ server: s }: { server: Server }) {
  const v = s.view
  if (v.state === 'disabled') {
    return (
      <Card title="Status">
        <Endpoint server={s} />
        <p className="mt-4 mb-0 text-sm text-on-surface-variant">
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
        <Endpoint server={s} />
        <p className="mt-4 mb-3 text-sm text-on-surface">It should be listening there, and is not:</p>
        <Verbatim>{v.error ?? 'not running'}</Verbatim>
        {(denied || inUse) && (
          <p className="mt-3 mb-0 text-sm text-on-surface-variant">
            {denied
              ? 'Ports below 1024 need root or the CAP_NET_BIND_SERVICE capability. Choose a port from 1024 up, or give pipelette the capability.'
              : 'Another program, or another server here, already listens on that port. Choose another port.'} The address is in{' '}
            <InlineLink href={serverHref(s.uid, 'settings')}>Settings</InlineLink>.
          </p>
        )}
      </Card>
    )
  }
  return (
    <Card title="Status">
      <Endpoint server={s} />
      <div className="mt-4" />
      <StatGrid columns={4}>
        <Stat label="Open" value={v.conns} hint={`of ${v.max_conns} at most`} dense />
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
