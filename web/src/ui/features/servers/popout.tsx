import { useEffect } from 'react'
import { api } from '../../../api/client'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { Empty, ErrorBanner, Loading } from '../../primitives'
import { Session } from './terminal'

/**
 * /popout/terminal/<id>[?account=<id>]: a server's terminal alone, filling
 * a window of its own (the Terminal page's "Open in a window"), signed in
 * as the account given or asking at login.
 */
export default function TerminalPopout({ id }: { id: number }) {
  const account = accountParam()
  const server = useLoader((signal) => api.servers.get(id, signal), { deps: [id] })
  const acc = useLoader((signal) => (account === undefined ? Promise.resolve(null) : api.accounts.get(account, signal)), {
    deps: [account],
  })

  const name = server.data?.name
  useEffect(() => {
    if (name !== undefined) document.title = `${name} · terminal · pipelette`
  }, [name])

  if (server.data === null || (account !== undefined && acc.data === null)) {
    if (server.loading || acc.loading) return <Loading />
    return (
      <div className="p-6">
        <ErrorBanner error={server.error || acc.error} />
        <Empty>No such server or account: it may have been removed.</Empty>
      </div>
    )
  }
  const mode = acc.data !== null ? `signed in as ${acc.data.name}` : 'asks at login'
  return (
    <Session
      server={new Server(server.data)}
      opened={{ account, mode: `${server.data.name} · ${mode}` }}
      onReconnect={() => window.location.reload()}
      fill
    />
  )
}

function accountParam(): number | undefined {
  const v = new URLSearchParams(window.location.search).get('account')
  return v !== null && /^\d+$/.test(v) ? Number(v) : undefined
}
