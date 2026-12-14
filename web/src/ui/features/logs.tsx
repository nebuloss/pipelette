import { useState } from 'react'
import { api, type LogQuery } from '../../api/client'
import type { LogRecord } from '../../api/types'
import type { Server } from '../domain/server'
import { sameDayStamp } from '../format/time'
import { useLoader } from '../hooks'
import { Card, Chip, ErrorState, Freshness, Loading, Muted, SearchField, Segmented, Stack, Table, Td, Tr } from '../primitives'

type Level = NonNullable<LogQuery['level']>

const LEVELS: { id: Level; label: string; content: string }[] = [
  { id: 'debug', label: 'Debug and up', content: 'Debug' },
  { id: 'info', label: 'Info and up', content: 'Info' },
  { id: 'warn', label: 'Warnings and errors', content: 'Warn' },
  { id: 'error', label: 'Errors', content: 'Error' },
]

/** How often the logs are read again. */
const EVERY_MS = 3000
/** How many records a page shows. */
const LIMIT = 500

const toneOf = (level: string) => (level === 'ERROR' ? 'error' : level === 'WARN' ? 'warn' : level === 'INFO' ? 'ok' : 'neutral')

/** The attributes that say where a record comes from, first; the rest after, by name. */
const FIRST = ['listener', 'session', 'proto', 'remote', 'user']

function attrsOf(r: LogRecord, server: boolean): [string, string][] {
  const all = Object.entries(r.attrs ?? {}).filter(([k]) => !(server && k === 'listener'))
  const rank = (k: string) => {
    const i = FIRST.indexOf(k)
    return i < 0 ? FIRST.length : i
  }
  return all.sort(([a], [b]) => rank(a) - rank(b) || a.localeCompare(b))
}

/**
 * pipelette's log, newest first, read every few seconds: one server's (its
 * Logs page) or every one's (Traffic › Logs). The latest 5000 records are
 * kept in memory, debug included, whatever level the log file is written at.
 */
export function LogsCard({ server }: { server?: Server }) {
  const [level, setLevel] = useState<Level>('info')
  const [q, setQ] = useState('')
  const query: LogQuery = { level, q: q.trim(), limit: LIMIT }
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader(
    (signal) => (server !== undefined ? api.logs.of(server.uid, query, signal) : api.logs.all(query, signal)),
    { deps: [server?.uid, level, q], every: EVERY_MS },
  )
  return (
    <Card
      title="Logs"
      aside={<Freshness updatedAt={updatedAt} refreshing={refreshing} every={EVERY_MS} />}
      info={
        <>
          <p>
            {server !== undefined ? `What pipelette logged about ${server.name}` : "Everything pipelette logged"}: connections,
            sign-ins, protocol negotiation (at debug), sessions and their end, errors. Newest first; the latest {LIMIT} that
            match.
          </p>
          <p>Kept in memory, the latest 5000 records, debug included; a restart empties it.</p>
        </>
      }
    >
      <Stack gap={4}>
        <div className="flex flex-wrap items-center gap-3">
          <Segmented label="Level" options={LEVELS} value={level} onChange={setLevel} />
          <SearchField label="Find in the messages and their fields" value={q} onChange={setQ} />
        </div>
        {loading && data === null ? (
          <Loading />
        ) : data === null ? (
          <ErrorState message={error} onRetry={() => void reload()} />
        ) : data.length === 0 ? (
          <Muted>Nothing logged{q !== '' ? ' that matches' : ''} at this level.</Muted>
        ) : (
          <Table head={['Time', 'Level', 'Message', 'Details']} cap>
            {data.map((r) => (
              <Tr key={r.seq}>
                <Td muted nowrap mono>
                  {sameDayStamp(r.time)}
                </Td>
                <Td nowrap>
                  <Chip tone={toneOf(r.level)}>{r.level.toLowerCase()}</Chip>
                </Td>
                <Td nowrap>
                  {r.msg}
                  {server === undefined && r.attrs?.listener !== undefined && <Muted size="xs"> · {r.attrs.listener}</Muted>}
                </Td>
                <Td>
                  <span className="font-mono text-xs break-all text-on-surface-variant">
                    {attrsOf(r, true)
                      .map(([k, v]) => `${k}=${v}`)
                      .join('  ')}
                  </span>
                </Td>
              </Tr>
            ))}
          </Table>
        )}
      </Stack>
    </Card>
  )
}
