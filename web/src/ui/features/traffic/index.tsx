import type { ReactNode } from 'react'
import type { TrafficPageId } from '../../route'
import { FitContext } from '../../primitives'
import { LogsCard } from '../logs'
import { ApiCalls } from './api-calls'
import { TrafficConnections, TrafficOverview } from './overview'

/**
 * Monitor, as claudication's Gateway: its own path the load across every
 * server (figures, per server, the latest connections), then a page per log
 * (route.ts, TRAFFIC_PAGES): every connection, and the admin API's calls.
 */
/** Under a table: its card's bottom padding and the page's (main's pb-6). */
const FIT = { bottom: 24 + 24 }

/** Monitor's pages do not scroll: their tables do, each ending at the window's bottom. */
export default function Traffic({ page }: { page: TrafficPageId }) {
  return <FitContext.Provider value={FIT}>{pageOf(page)}</FitContext.Provider>
}

function pageOf(page: TrafficPageId): ReactNode {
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
