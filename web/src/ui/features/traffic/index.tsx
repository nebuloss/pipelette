import type { TrafficPageId } from '../../route'
import { LogsCard } from '../logs'
import { ApiCalls } from './api-calls'
import { TrafficConnections, TrafficOverview } from './overview'

/**
 * Monitor, as claudication's Gateway: its own path the load across every
 * server (figures, per server, the latest connections), then a page per log
 * (route.ts, TRAFFIC_PAGES): every connection, and the admin API's calls.
 */
export default function Traffic({ page }: { page: TrafficPageId }) {
  switch (page) {
    case '':
      return <TrafficOverview />
    case 'connections':
      return <TrafficConnections />
    case 'api':
      return <ApiCalls />
    case 'logs':
      return <LogsCard />
  }
}
