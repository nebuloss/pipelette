import { useMemo } from 'react'
import { api } from '../../../api/client'
import { ConnectionRecord } from '../../domain/connection'
import type { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { trafficHref } from '../../route'
import { Card, ErrorState, Freshness, InlineLink, Loading, Muted } from '../../primitives'
import { ConnectionsTable, type ServerRef } from '../traffic/connections'
import { POLL_MS } from './parts'

/** How many of its latest connections a server's Connections page reads. */
const LIMIT = 200

/**
 * /servers/<uid>/requests: what came to this server, as claudication's
 * Requests for a client: the open connections first, then the latest ended,
 * read again every few seconds.
 */
export function RequestsCard({ server }: { server: Server }) {
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader(
    (signal) => api.connections.of(server.uid, LIMIT, signal),
    { deps: [server.uid], every: POLL_MS },
  )
  // The servers by id: the proxy a connection came through, the server a
  // proxy's tunnel reached.
  const servers = useLoader((signal) => api.servers.list(signal), { every: POLL_MS * 6 })
  const byId = useMemo(() => new Map((servers.data ?? []).map((s) => [s.id, s])), [servers.data])
  const serverOf = (id: number): ServerRef => {
    const s = byId.get(id)
    return s === undefined ? { name: `#${id}` } : { name: s.name, uid: s.uid }
  }
  return (
    <Card
      title="Connections"
      aside={<Freshness updatedAt={updatedAt} refreshing={refreshing} every={POLL_MS} />}
      info={
        <>
          <p>
            Every connection to {server.name}: open ones first, counting, then the latest {LIMIT} ended, newest first.
            The admin terminal's are marked, and those that came through a proxy name it; on a proxy, each tunnel names
            the server it reached. A failed one unfolds its error.
          </p>
          <p>
            Every server's are in <InlineLink href={trafficHref('connections')}>Monitor</InlineLink>.
          </p>
        </>
      }
    >
      {loading && data === null ? (
        <Loading />
      ) : data === null ? (
        <ErrorState message={error} onRetry={() => void reload()} />
      ) : (
        <ConnectionsTable records={ConnectionRecord.all(data)} serverOf={serverOf} emptyText="No connections yet: none has come since the log began." />
      )}
      {data !== null && data.length >= LIMIT && (
        <div className="mt-3">
          <Muted size="xs">The latest {LIMIT} ended are shown.</Muted>
        </div>
      )}
    </Card>
  )
}
