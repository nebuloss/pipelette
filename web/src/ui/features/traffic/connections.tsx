import { Fragment, useState } from 'react'
import type { ConnectionOutcome } from '../../../api/client'
import { OUTCOMES, type ConnectionRecord } from '../../domain/connection'
import { ago, between, bytes, sameDayStamp } from '../../format'
import { useNow } from '../../hooks'
import { serverHref } from '../../route'
import { AppLink, Chip, Empty, Muted, Segmented, Table, Td, Tr, TrDetail, Verbatim } from '../../primitives'

type Filter = ConnectionOutcome | 'all'

/** A server as a connection row names it: a removed one has no page, only its number. */
export type ServerRef = { name: string; uid?: string }

/** The Server column's cell: a link to the server's Connections page, by its UID. */
function ServerCell({ server: s }: { server: ServerRef }) {
  if (s.uid === undefined) return <span className="text-on-surface-variant">{s.name}</span>
  return (
    <AppLink href={serverHref(s.uid, 'requests')} cell strong>
      {s.name}
    </AppLink>
  )
}

/** A connection's outcome as its chip; an open one carries a live dot. */
export function OutcomeChip({ record: r }: { record: ConnectionRecord }) {
  return (
    <Chip tone={r.tone}>
      {r.open && (
        <span className="relative flex size-2" aria-hidden>
          <span className="absolute inline-flex size-full animate-ping rounded-full bg-success opacity-60" />
          <span className="relative inline-flex size-2 rounded-full bg-success" />
        </span>
      )}
      {r.outcomeLabel}
    </Chip>
  )
}

/**
 * The connection log as a table, as claudication's request log: when (its
 * age, the instant on hover), from where, who signed in, how (the admin
 * terminal says so), for how long (counting while open), the bytes each way
 * and how it ended. A failed one unfolds its error. Filtered by outcome
 * above, with each outcome's count; `server` adds a Server column linking to
 * that server's Connections page.
 */
export function ConnectionsTable({
  records,
  server,
  serverOf = server ?? ((id) => ({ name: `#${id}` })),
  emptyText = 'No connections yet.',
}: {
  records: ConnectionRecord[]
  /**
   * A connection's server, by the listener_id it carries: its name, and its
   * UID to link to while it exists. Adds the Server column.
   */
  server?: (id: number) => ServerRef
  /**
   * A server by its listener_id, for the proxy a connection came through
   * and the server a proxy's tunnel reached; `server` when left out.
   */
  serverOf?: (id: number) => ServerRef
  emptyText?: string
}) {
  const now = useNow()
  const [filter, setFilter] = useState<Filter>('all')
  const [shown, setShown] = useState('')
  const count = (o: ConnectionOutcome) => records.filter((r) => r.row.outcome === o).length
  const rows = filter === 'all' ? records : records.filter((r) => r.row.outcome === filter)
  // A proxy's connections say where each tunnel went.
  const reached = records.some((r) => r.reachedId !== 0)
  const head = [
    'Time',
    ...(server !== undefined ? ['Server'] : []),
    'Remote',
    'User',
    'Via',
    ...(reached ? ['Reached'] : []),
    { label: 'Duration', align: 'end' as const },
    { label: 'In', align: 'end' as const },
    { label: 'Out', align: 'end' as const },
    'Outcome',
  ]

  if (records.length === 0) return <Empty>{emptyText}</Empty>
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-3">
        <Segmented<Filter>
          label="Outcome"
          value={filter}
          onChange={setFilter}
          options={[
            { id: 'all', label: 'Every connection', content: `All ${records.length}` },
            ...OUTCOMES.map((o) => ({ id: o, label: `Only ${o}`, content: `${o} ${count(o)}` })),
          ]}
        />
        <Muted as="span" size="xs">
          {rows.length} shown · open first, then the latest ended
        </Muted>
      </div>
      {rows.length === 0 ? (
        <Empty>No {filter} connections among these.</Empty>
      ) : (
        <Table cap head={head}>
          {rows.map((r) => {
            const c = r.row
            const open = shown === r.key
            const canOpen = r.error !== ''
            return (
              <Fragment key={r.key}>
                <Tr onClick={canOpen ? () => setShown(open ? '' : r.key) : undefined} selected={open}>
                  <Td nums nowrap muted title={new Date(c.started).toLocaleString()}>
                    {sameDayStamp(c.started)}
                    <div className="text-[11px]">{ago(c.started, now)}</div>
                  </Td>
                  {server !== undefined && (
                    <Td nowrap>
                      <ServerCell server={server(c.listener_id)} />
                    </Td>
                  )}
                  <Td mono nowrap muted>
                    {c.remote}
                  </Td>
                  <Td nowrap>{c.user !== undefined && c.user !== '' ? c.user : <Muted as="span">—</Muted>}</Td>
                  <Td nowrap>
                    {r.fromTerminal ? (
                      <Chip>admin terminal</Chip>
                    ) : r.proxyId !== 0 ? (
                      <span className="text-on-surface-variant">
                        through <ServerCell server={serverOf(r.proxyId)} />
                      </span>
                    ) : (
                      <Muted as="span">network</Muted>
                    )}
                  </Td>
                  {reached && (
                    <Td nowrap>
                      {r.reachedId !== 0 ? <ServerCell server={serverOf(r.reachedId)} /> : <Muted as="span">—</Muted>}
                    </Td>
                  )}
                  <Td nums nowrap align="end" title={c.ended !== undefined ? `ended ${new Date(c.ended).toLocaleString()}` : 'still open'}>
                    {between(c.started, c.ended, now)}
                  </Td>
                  <Td nums nowrap align="end" title={`${c.bytes_in.toLocaleString()} bytes from the client`}>
                    {bytes(c.bytes_in)}
                  </Td>
                  <Td nums nowrap align="end" title={`${c.bytes_out.toLocaleString()} bytes to the client`}>
                    {bytes(c.bytes_out)}
                  </Td>
                  <Td nowrap title={canOpen ? `${r.error} (click the row for all of it)` : undefined}>
                    <OutcomeChip record={r} />
                  </Td>
                </Tr>
                {open && (
                  <TrDetail colSpan={head.length}>
                    <Verbatim>{r.error}</Verbatim>
                  </TrDetail>
                )}
              </Fragment>
            )
          })}
        </Table>
      )}
    </div>
  )
}
