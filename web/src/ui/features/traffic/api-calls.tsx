import { useEffect, useMemo, useState } from 'react'
import { api } from '../../../api/client'
import { ApiCallRecord, tokenWho } from '../../domain/connection'
import { ago, millis, sameDayStamp } from '../../format'
import { useLoader, useNow } from '../../hooks'
import { API_KEYS, pathOf, trafficHref } from '../../route'
import {
  Card,
  Chip,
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

/** The `who` filter in the query string: ?who=token:deploy-bot, absent for everyone. */
function whoFromSearch(): string {
  return new URLSearchParams(window.location.search).get('who') ?? ''
}

/**
 * The admin API's calls, newest first, read again every few seconds: every
 * call an API token made, and every change made signed in (sign-in attempts
 * too); the UI's own reads are not logged. `who` narrows it, from a token's
 * row in Settings → API keys, or the select above the table.
 */
export function ApiCalls() {
  const [who, setWho] = useState(whoFromSearch)
  useEffect(() => {
    const onPop = () => setWho(whoFromSearch())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [])
  const narrow = (w: string) => {
    setWho(w)
    // The filter is part of the address, so a link lands on it.
    window.history.replaceState(null, '', w === '' ? window.location.pathname : `${window.location.pathname}?who=${encodeURIComponent(w)}`)
  }

  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.apiCalls.list(LIMIT, signal), { every: POLL_MS })
  const records = useMemo(() => (data ?? []).map((r) => new ApiCallRecord(r)), [data])
  const options = useMemo(() => {
    const whos = [...new Set(records.map((r) => r.row.who))].sort()
    if (who !== '' && !whos.includes(who)) whos.push(who)
    const opts: SelectOption[] = [{ value: '', label: 'Everyone', hint: 'every call logged' }]
    for (const w of whos) {
      const r = new ApiCallRecord({ id: 0, at: '', who: w, method: '', path: '', status: 0, duration_ms: 0 })
      opts.push({ value: w, label: r.whoLabel, hint: w === 'admin' ? 'changes made in this UI' : `API token · ${w}` })
    }
    return opts
  }, [records, who])
  const rows = who === '' ? records : records.filter((r) => r.row.who === who)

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
            <Select label="Source" value={who} options={options} onChange={narrow} width="fixed" />
            <Muted as="span" size="xs">
              {rows.length} shown
            </Muted>
          </div>
          {rows.length === 0 ? (
            <Empty>{who === '' ? 'No API calls logged yet.' : 'None of the calls logged is this one’s.'}</Empty>
          ) : (
            <ApiCallsTable records={rows} />
          )}
        </div>
      )}
    </Card>
  )
}

/** The calls as a table: when, from where (token or signed in, and IP), what (method and path), the answer's status, how long. */
export function ApiCallsTable({ records, showWho = true }: { records: ApiCallRecord[]; showWho?: boolean }) {
  const now = useNow()
  return (
    <Table cap head={['Time', ...(showWho ? ['Source'] : []), 'Call', 'Status', { label: 'Duration', align: 'end' as const }]}>
      {records.map((r) => {
        const c = r.row
        return (
          <Tr key={c.id}>
            <Td nums nowrap muted title={new Date(c.at).toLocaleString()}>
              {sameDayStamp(c.at)}
              <div className="text-[11px]">{ago(c.at, now)}</div>
            </Td>
            {showWho && (
              <Td nowrap>
                {r.token !== '' && r.token !== '?' ? (
                  <Chip tone="neutral">
                    <span className="font-mono">{r.token}</span>
                  </Chip>
                ) : (
                  <Muted as="span">{r.whoLabel}</Muted>
                )}
                {r.ip !== '' && <div className="font-mono text-[11px] text-on-surface-variant">{r.ip}</div>}
              </Td>
            )}
            <Td>
              <span className="font-mono text-xs">
                <span className="font-semibold">{c.method}</span> {c.path}
              </span>
            </Td>
            <Td nowrap>
              <Chip tone={r.tone}>{c.status}</Chip>
            </Td>
            <Td nums nowrap align="end">
              {millis(c.duration_ms)}
            </Td>
          </Tr>
        )
      })}
    </Table>
  )
}

/** Where a token's calls are listed: API calls, narrowed to it. */
export const tokenCallsHref = (name: string) => trafficHref('api', `who=${encodeURIComponent(tokenWho(name))}`)
