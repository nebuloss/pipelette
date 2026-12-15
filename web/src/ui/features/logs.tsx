import { useState, type ReactNode } from 'react'
import { api, type LogQuery } from '../../api/client'
import type { LogRecord } from '../../api/types'
import type { Server } from '../domain/server'
import { sameDayStamp } from '../format/time'
import { useLoader } from '../hooks'
import { Card, Chip, CopyButton, ErrorState, Freshness, KeyValue, Loading, Modal, Muted, Overline, SearchField, Segmented, Stack, Table, Td, Tr } from '../primitives'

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

/** Where a record comes from: these fields, by these names, in this order. */
const SOURCE: [string, string][] = [
  ['listener', 'Server'],
  ['session', 'Session'],
  ['proto', 'Protocol'],
  ['user', 'User'],
  ['remote', 'Remote'],
  ['terminal', 'Admin terminal'],
]
/** Fields that say what went wrong: shown whole, apart. */
const PROBLEM = ['err', 'error', 'reason']
/** Fields only the program uses. */
const HIDDEN = ['listener_id']

/** A short "where": server, session, who, for the table's row. */
function whereOf(r: LogRecord, server: boolean): string {
  const a = r.attrs ?? {}
  return [
    !server && a.listener,
    a.session !== undefined && `session ${a.session}`,
    a.user,
    a.remote,
  ]
    .filter((x): x is string => typeof x === 'string' && x !== '')
    .join(' · ')
}

/** The record as text, to paste into an issue or a message. */
function asText(r: LogRecord): string {
  const fields = Object.entries(r.attrs ?? {}).map(([k, v]) => `${k}=${v}`)
  return [`${r.time} ${r.level} ${r.msg}`, ...fields].join('\n')
}

/** One log record, in full: when, where it comes from, every field. */
function LogDetail({ record: r, onClose }: { record: LogRecord; onClose: () => void }) {
  const a = r.attrs ?? {}
  const source = SOURCE.filter(([k]) => a[k] !== undefined).map(([k, label]): [string, string] => [label, a[k] ?? ''])
  const problems = PROBLEM.filter((k) => a[k] !== undefined)
  const known = new Set([...SOURCE.map(([k]) => k), ...PROBLEM, ...HIDDEN])
  const rest = Object.entries(a)
    .filter(([k]) => !known.has(k))
    .sort(([x], [y]) => x.localeCompare(y))
  return (
    <Modal title="Log record" onClose={onClose} size="lg">
      <Stack>
        <div className="flex flex-wrap items-center gap-3">
          <Chip tone={toneOf(r.level)}>{r.level.toLowerCase()}</Chip>
          <span className="font-medium text-on-surface">{r.msg}</span>
          <span className="flex-grow" />
          <CopyButton label="Copy record" value={asText(r)} />
        </div>
        <KeyValue
          items={[
            // The exact instant: what gets matched against a client's own log.
            ['Time', <span className="tabular-nums">{r.time}</span>],
            ...source,
          ]}
        />
        {problems.map((k) => (
          <div key={k}>
            <Overline as="div">{k === 'reason' ? 'Reason' : 'Error'}</Overline>
            <pre className="m-0 mt-1 whitespace-pre-wrap break-words rounded-md bg-surface-low px-3 py-2 font-mono text-xs text-on-surface">
              {a[k]}
            </pre>
          </div>
        ))}
        {rest.length > 0 && (
          <div>
            <Overline as="div">Details</Overline>
            <div className="mt-2">
              <KeyValue items={rest.map(([k, v]): [string, ReactNode] => [k, <code className="break-all text-xs">{v}</code>])} />
            </div>
          </div>
        )}
      </Stack>
    </Modal>
  )
}

/**
 * pipelette's log, newest first, read every few seconds: one server's (its
 * Logs page) or every one's (Monitor › Logs). The latest 5000 records are
 * kept in memory, debug included, whatever level the log file is written at.
 */
export function LogsCard({ server }: { server?: Server }) {
  const [level, setLevel] = useState<Level>('info')
  const [q, setQ] = useState('')
  const [open, setOpen] = useState<LogRecord | null>(null)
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
          <Table head={['Time', 'Level', 'Message', 'Where']} cap>
            {data.map((r) => (
              <Tr key={r.seq} onClick={() => setOpen(r)} selected={open?.seq === r.seq}>
                <Td muted nowrap mono>
                  {sameDayStamp(r.time)}
                </Td>
                <Td nowrap>
                  <Chip tone={toneOf(r.level)}>{r.level.toLowerCase()}</Chip>
                </Td>
                <Td>
                  {r.msg}
                  {PROBLEM.some((k) => r.attrs?.[k] !== undefined) && <Muted size="xs"> · {r.attrs?.err ?? r.attrs?.error ?? r.attrs?.reason}</Muted>}
                </Td>
                <Td muted>
                  <span className="text-xs">{whereOf(r, server !== undefined)}</span>
                </Td>
              </Tr>
            ))}
          </Table>
        )}
      </Stack>
      {open !== null && <LogDetail record={open} onClose={() => setOpen(null)} />}
    </Card>
  )
}
