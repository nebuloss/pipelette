import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { serverHref } from '../../route'
import { Card, InlineLink, Stat, StatGrid, Verbatim } from '../../primitives'
import { ProxyCard } from './proxy'
import { ServerSetupCard } from './setup'

/**
 * /servers/<id>: the server's overview. Its four choices first (protocol,
 * port, terminal, application), read only, each Change leading to its
 * section in Settings; then its state now; a proxy's reach.
 */
export function ServerOverview({ server }: { server: Server }) {
  const catalog = useCatalog()
  const protocol = catalog.extension(KIND.protocol, server.view.proto)
  return (
    <>
      <ServerSetupCard server={server} />
      <StatusCard server={server} />
      {protocol?.proxy !== undefined && <ProxyCard server={server} />}
    </>
  )
}

/** Its figures now: connections open, accepted and refused, since when; or why it is not listening. */
function StatusCard({ server: s }: { server: Server }) {
  const v = s.view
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
  return (
    <Card title="Status">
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
