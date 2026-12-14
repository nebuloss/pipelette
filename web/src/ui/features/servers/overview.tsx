import type { Server } from '../../domain/server'
import { landingTitle } from '../../domain/catalog'
import { serverHref } from '../../route'
import { Card, Chip, InlineLink, Stat, StatGrid, Verbatim } from '../../primitives'
import { StateChip } from './parts'

/**
 * /servers/<id>: the server's overview. What it does now; its accounts, its
 * terminal and its settings are pages of their own beside it.
 */
export function ServerOverview({ server }: { server: Server }) {
  return <StatusCard server={server} />
}

/** Its state now: where it listens and since when, and its connections; or why it does not. */
function StatusCard({ server: s }: { server: Server }) {
  const v = s.view
  if (v.state === 'disabled') {
    return (
      <Card title="Status" aside={<Chip>off</Chip>}>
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
      <Card title="Status" aside={<StateChip server={s} />}>
        <p className="mt-0 mb-3 text-sm text-on-surface">It should be listening on {v.addr}, and is not:</p>
        <Verbatim>{v.error ?? 'not running'}</Verbatim>
        {(denied || inUse) && (
          <p className="mt-3 mb-0 text-sm text-on-surface-variant">
            {denied
              ? 'Ports below 1024 need root or the CAP_NET_BIND_SERVICE capability. Choose a port from 1024 up, or give pipelette the capability.'
              : 'Another program, or another server here, already listens on that port. Choose another port.'}{' '}
            <InlineLink href={serverHref(s.id, 'settings')}>Settings</InlineLink> has the address.
          </p>
        )}
      </Card>
    )
  }
  return (
    <Card title="Status" aside={<StateChip server={s} />}>
      <StatGrid columns={5}>
        <Stat label="Listening on" value={<span className="font-mono text-base">{v.bound ?? v.addr}</span>} hint={since(v.since)} dense />
        <Stat label="Open" value={v.conns} hint={`of ${v.max_conns} at most`} dense />
        <Stat label="Accepted" value={v.total} hint="since it started" dense />
        <Stat label="Refused" value={v.refused} hint="over the limit" tone={v.refused > 0 ? 'warn' : undefined} dense />
        <Stat label="Lands in" value={<span className="text-base">{s.forcedBackend !== '' ? landingTitle(s.forcedBackend) : "account's own"}</span>} hint={`TERM ${v.term}`} dense />
      </StatGrid>
    </Card>
  )
}

/** "since 14:02", or the date too when it is not today's. */
function since(iso: string | undefined): string {
  if (iso === undefined || iso === '') return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const today = new Date().toDateString() === d.toDateString()
  return `since ${today ? d.toLocaleTimeString() : d.toLocaleString()}`
}
