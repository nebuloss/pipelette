import { api } from '../../api/client'
import { useCatalog } from '../catalog'
import { Server } from '../domain/server'
import { useLoader, useNow } from '../hooks'
import { serverHref } from '../route'
import { AppLink, Card, ErrorBanner, Freshness, Loading, Page, Stat, StatGrid, Stack, tile } from '../primitives'
import { HealthCard } from './health'
import { POLL_MS } from './servers/parts'

/** "3 d 4 h", "12 min": how long since an instant. */
function uptime(iso: string, now: number): string {
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return '—'
  const s = Math.max(0, Math.floor((now - t) / 1000))
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return `${d} d ${h} h`
  if (h > 0) return `${h} h ${m} min`
  if (m > 0) return `${m} min`
  return `${s} s`
}

/**
 * The first page: what runs, what failed, how many are connected. A failed
 * server is listed with its reason, since it is the one thing to act on.
 */
export default function Overview() {
  const catalog = useCatalog()
  const now = useNow(30_000)
  const overview = useLoader((signal) => api.status.overview(signal), { every: POLL_MS })
  const servers = useLoader((signal) => api.servers.list(signal), { every: POLL_MS })
  const o = overview.data
  // Partly running ones too: an address of theirs is not listening.
  const failed = (servers.data ?? []).map((v) => new Server(v)).filter((s) => s.failed || s.view.state === 'partial')

  return (
    <Page>
      <Card title="pipelette" aside={<Freshness updatedAt={overview.updatedAt} refreshing={overview.refreshing} every={POLL_MS} />}>
        <ErrorBanner error={overview.error} className="mb-4" />
        {o === null ? (
          <Loading />
        ) : (
          <StatGrid columns={4}>
            <Stat
              label="Servers running"
              value={o.running}
              hint={`of ${o.listeners}${(o.partial ?? 0) > 0 ? `, ${o.partial} partly` : ''}`} tone={o.running > 0 ? 'ok' : undefined} />
            <Stat label="Failed" value={o.failed} hint="should run and do not" tone={o.failed > 0 ? 'error' : undefined} />
            <Stat label="Switched off" value={o.disabled} />
            <Stat label="Open connections" value={o.conns} hint={`${o.sessions} live session${o.sessions === 1 ? '' : 's'}`} />
            <Stat label="Accounts" value={o.accounts} hint="over every server" />
            <Stat label="Up for" value={uptime(o.started, now)} hint={`since ${new Date(o.started).toLocaleString()}`} />
            <Stat label="Version" value={<span className="font-mono text-base">{o.version}</span>} />
          </StatGrid>
        )}
      </Card>

      {o !== null && o.process !== undefined && <HealthCard p={o.process} />}

      {failed.length > 0 && (
        <Card
          title="Failed servers"
          info={<p>Stored and switched on, but not listening, or not on all their addresses. Open one to see why and fix it.</p>}
        >
          <Stack gap={2} as="ul">
            {failed.map((s) => (
              <li key={s.id} className={`${tile} px-4 py-3`}>
                <div className="flex flex-wrap items-baseline gap-x-3">
                  <AppLink href={serverHref(s.uid)} strong>
                    {s.name}
                  </AppLink>
                  <span className="text-xs text-on-surface-variant">
                    {catalog.protocolTitle(s.view.proto)} · {s.where}
                    {s.failed ? '' : ' · partly running'}
                  </span>
                </div>
                <p className="m-0 mt-1 font-mono text-xs break-words text-error">{s.view.error}</p>
              </li>
            ))}
          </Stack>
        </Card>
      )}
    </Page>
  )
}
