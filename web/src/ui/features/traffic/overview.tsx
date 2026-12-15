import { useMemo } from 'react'
import { api, type ListenerView } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { ConnectionRecord } from '../../domain/connection'
import { bytes, compact } from '../../format'
import { useLoader } from '../../hooks'
import { navigate, serverHref, trafficHref } from '../../route'
import { AppLink, Button, Card, Empty, ErrorState, Freshness, Loading, Muted, Page, Stack, Stat, StatGrid, Tip } from '../../primitives'
import { POLL_MS } from '../servers/parts'
import { ConnectionsTable, type ServerRef } from './connections'

/** How much of the log Traffic reads: the most the API gives. */
const LIMIT = 500
const HOUR = 3_600_000
const DAY = 24 * HOUR

/** Every server's connections and the servers' names, read again every few seconds. */
function useTraffic() {
  const conns = useLoader((signal) => api.connections.all(LIMIT, signal), { every: POLL_MS })
  const servers = useLoader((signal) => api.servers.list(signal), { every: POLL_MS * 6 })
  const records = useMemo(() => (conns.data === null ? null : ConnectionRecord.all(conns.data)), [conns.data])
  const byId = useMemo(() => new Map((servers.data ?? []).map((s) => [s.id, s])), [servers.data])
  // Connections carry the server's row number; links name it by its UID.
  const serverOf = (id: number): ServerRef => {
    const s = byId.get(id)
    return s === undefined ? { name: `#${id}` } : { name: s.name, uid: s.uid }
  }
  return { conns, records, servers: servers.data ?? [], serverOf }
}

/** /monitor: what came to every server, as figures, then per server, then the latest. */
export function TrafficOverview() {
  const { conns, records, servers, serverOf } = useTraffic()
  const fresh = <Freshness updatedAt={conns.updatedAt} refreshing={conns.refreshing} every={POLL_MS} />
  if (records === null) {
    return (
      <Page>
        <Card title="Monitor">{conns.loading ? <Loading /> : <ErrorState message={conns.error} onRetry={() => void conns.reload()} />}</Card>
      </Page>
    )
  }
  return (
    <Page>
      <Card title="Connections by server" aside={fresh} info={<p>Every server's connections, from the latest {LIMIT} the log keeps and those open now.</p>}>
        <Figures records={records} />
      </Card>
      <Card title="Per server" info={<p>Connections per server, among those read; the open ones in the bar's darker part.</p>}>
        <PerServer records={records} servers={servers} />
      </Card>
      <Card
        title="Latest connections"
        aside={
          <Button variant="text" icon="next" onClick={() => navigate(trafficHref('connections'))}>
            All connections
          </Button>
        }
      >
        <ConnectionsTable records={records.slice(0, 100)} server={serverOf} />
      </Card>
    </Page>
  )
}

/** /monitor/connections: the whole log, with the Server column. */
export function TrafficConnections() {
  const { conns, records, serverOf } = useTraffic()
  return (
    <Page>
      <Card
        title="Connections"
        aside={<Freshness updatedAt={conns.updatedAt} refreshing={conns.refreshing} every={POLL_MS} />}
        info={<p>Every server's connections: open ones first, then the latest {LIMIT} ended, newest first. A server's name opens its own Requests.</p>}
      >
        {records === null ? (
          conns.loading ? <Loading /> : <ErrorState message={conns.error} onRetry={() => void conns.reload()} />
        ) : (
          <ConnectionsTable records={records} server={serverOf} />
        )}
      </Card>
    </Page>
  )
}

function Figures({ records }: { records: ConnectionRecord[] }) {
  const now = Date.now()
  const open = records.filter((r) => r.open).length
  const hour = records.filter((r) => r.within(HOUR, now)).length
  const day = records.filter((r) => r.within(DAY, now)).length
  const refused = records.filter((r) => r.row.outcome === 'refused' && r.within(DAY, now)).length
  const errors = records.filter((r) => r.row.outcome === 'error' && r.within(DAY, now)).length
  const bin = records.reduce((n, r) => n + r.row.bytes_in, 0)
  const bout = records.reduce((n, r) => n + r.row.bytes_out, 0)
  return (
    <Stack gap={3}>
      <StatGrid columns={5}>
        <Stat label="Open now" value={compact(open)} tone={open > 0 ? 'ok' : undefined} dense />
        <Stat label="Last hour" value={compact(hour)} hint="connections" dense />
        <Stat label="Last 24 hours" value={compact(day)} hint="connections" dense />
        <Stat label="Refused" value={compact(refused)} hint="last 24 hours, over max connections" tone={refused > 0 ? 'error' : undefined} dense />
        <Stat label="Errors" value={compact(errors)} hint="last 24 hours" tone={errors > 0 ? 'warn' : undefined} dense />
      </StatGrid>
      <StatGrid columns={2}>
        <Stat label="Bytes in" value={bytes(bin)} hint="from clients, over those read" dense />
        <Stat label="Bytes out" value={bytes(bout)} hint="to clients, over those read" dense />
      </StatGrid>
      {records.length >= LIMIT && <Muted size="xs">Counted over the latest {LIMIT}: older ones are not read here.</Muted>}
    </Stack>
  )
}

/** A bar per server, longest first: its connections, the open ones darker. */
function PerServer({ records, servers }: { records: ConnectionRecord[]; servers: ListenerView[] }) {
  const catalog = useCatalog()
  const counts = new Map<number, { all: number; open: number }>()
  for (const r of records) {
    const c = counts.get(r.row.listener_id) ?? { all: 0, open: 0 }
    c.all++
    if (r.open) c.open++
    counts.set(r.row.listener_id, c)
  }
  const rows = servers
    .map((s) => ({ s, c: counts.get(s.id) ?? { all: 0, open: 0 } }))
    .sort((a, b) => b.c.all - a.c.all || a.s.name.localeCompare(b.s.name))
  if (rows.length === 0) return <Empty>No servers yet.</Empty>
  const max = Math.max(1, ...rows.map((r) => r.c.all))
  return (
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {rows.map(({ s, c }) => (
        <li key={s.id} className="grid grid-cols-[minmax(8rem,14rem)_1fr_auto] items-center gap-3 text-sm">
          <span className="truncate">
            <AppLink href={serverHref(s.uid, 'requests')} strong>
              {s.name}
            </AppLink>{' '}
            <span className="text-xs text-on-surface-variant">{catalog.protocolTitle(s.proto)}</span>
          </span>
          <Tip tip={`${c.all} connections, ${c.open} open now`} block>
            <div className="h-3 w-full overflow-hidden rounded-full bg-surface-high">
              <div className="flex h-full" style={{ width: `${(c.all / max) * 100}%` }}>
                <div className="h-full bg-primary" style={{ width: c.all === 0 ? 0 : `${(c.open / c.all) * 100}%` }} />
                <div className="h-full flex-1 bg-primary/45" />
              </div>
            </div>
          </Tip>
          <span className="w-16 text-right tabular-nums">
            {compact(c.all)}
            {c.open > 0 && <span className="text-xs text-success"> · {c.open}</span>}
          </span>
        </li>
      ))}
    </ul>
  )
}
