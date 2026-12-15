import { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api/client'
import { ApiCallRecord } from '../../domain/connection'
import { millis } from '../../format'
import { fullStamp } from '../../format/time'
import { toneInk } from '../../styles/tone'
import { useLoader } from '../../hooks'
import { API_KEYS, pathOf } from '../../route'
import {
  Card,
  Empty,
  ErrorState,
  Freshness,
  InlineLink,
  Loading,
  Muted,
  Select,
  Table,
  Td,
  Tr,
  type SelectOption,
} from '../../primitives'
import { POLL_MS } from '../servers/parts'

/** How much of the API's log is read: the most it keeps. */
const LIMIT = 1000

/** The `ip` filter in the query string: ?ip=127.0.0.1, absent for every caller. */
function ipFromSearch(): string {
  return new URLSearchParams(window.location.search).get('ip') ?? ''
}

/**
 * The admin API's calls, newest first, read again every few seconds: every
 * call an API token made, and every change made signed in (sign-in attempts
 * too); the UI's own reads are not logged. The select above the table
 * narrows it to one caller's address.
 */
export function ApiCalls() {
  const [ip, setIp] = useState(ipFromSearch)
  useEffect(() => {
    const onPop = () => setIp(ipFromSearch())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const narrow = (v: string) => {
    setIp(v)
    // The filter is part of the address, so a link lands on it.
    window.history.replaceState(null, '', v === '' ? window.location.pathname : `${window.location.pathname}?ip=${encodeURIComponent(v)}`)
  }

  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.apiCalls.list(LIMIT, signal), { every: POLL_MS })
  const records = useMemo(() => (data ?? []).map((r) => new ApiCallRecord(r)), [data])
  const options = useMemo(() => {
    const ips = [...new Set(records.map((r) => r.ip).filter((x) => x !== ''))].sort()
    if (ip !== '' && !ips.includes(ip)) ips.push(ip)
    const opts: SelectOption[] = [{ value: '', label: 'Every address', hint: 'every call logged' }]
    for (const x of ips) opts.push({ value: x, label: x })
    return opts
  }, [records, ip])
  const rows = ip === '' ? records : records.filter((r) => r.ip === ip)

  return (
    <Card
      title="API calls"
      aside={<Freshness updatedAt={updatedAt} refreshing={refreshing} every={POLL_MS} />}
      info={
        <>
          <p>
            The admin API's log, newest first: every call made with an API token, and every change made signed in
            (sign-in attempts too). The UI's own reads are not logged.
          </p>
          <p>
            Tokens are made and revoked in <InlineLink href={pathOf('settings', API_KEYS)}>Settings → API keys</InlineLink>.
          </p>
        </>
      }
    >
      {loading && data === null ? (
        <Loading />
      ) : data === null ? (
        <ErrorState message={error} onRetry={() => void reload()} />
      ) : (
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <Select label="Source" value={ip} options={options} onChange={narrow} width="fixed" />
            <Muted as="span" size="xs">
              {rows.length} shown
            </Muted>
          </div>
          {rows.length === 0 ? (
            <Empty>{ip === '' ? 'No API calls logged yet.' : 'No call logged from this address.'}</Empty>
          ) : (
            <ApiCallsTable records={rows} />
          )}
        </div>
      )}
    </Card>
  )
}

/**
 * The calls as a log: when, the answer's status, how long, from which
 * address, then the call itself, which takes the rest of the line. One line
 * per call.
 */
export function ApiCallsTable({ records }: { records: ApiCallRecord[] }) {
  return (
    <Table
      cap
      dense
      head={[
        { label: 'Time', shrink: true },
        { label: 'Status', shrink: true },
        { label: 'Duration', shrink: true, align: 'end' as const },
        { label: 'Source', shrink: true },
        'Call',
      ]}
    >
      {records.map((r) => {
        const c = r.row
        return (
          <Tr key={c.id}>
            <Td muted nowrap mono>
              {fullStamp(c.at)}
            </Td>
            <Td nowrap>
              <span className={`font-mono text-xs font-semibold ${toneInk[r.tone]}`}>{c.status}</span>
            </Td>
            <Td nums nowrap align="end" mono>
              {millis(c.duration_ms)}
            </Td>
            <Td nowrap mono muted>
              {r.ip === '' ? '—' : r.ip}
            </Td>
            <Td truncate mono>
              <span className="font-semibold">{c.method}</span> {c.path}
            </Td>
          </Tr>
        )
      })}
    </Table>
  )
}
