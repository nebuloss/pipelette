import { useEffect, useState } from 'react'
import { api } from '../../../api/client'
import { useLoader } from '../../hooks'
import { Empty, ErrorBanner, Loading } from '../../primitives'
import { sessionLabel, SessionTerminal } from './terminal'

/**
 * /popout/terminal/<session-id>: one terminal session alone, filling a
 * window of its own (a session page's "Open in a window").
 */
export default function TerminalPopout({ id }: { id: string }) {
  const { data, error, loading, reload } = useLoader((signal) => api.terminals.get(id, signal), { deps: [id] })
  const [attach, setAttach] = useState(0)

  const title = data !== null ? `${data.server} · ${sessionLabel(data)}` : undefined
  useEffect(() => {
    if (title !== undefined) document.title = `${title} · pipelette`
  }, [title])

  if (data === null) {
    if (loading) return <Loading />
    return (
      <div className="p-6">
        <ErrorBanner error={error} />
        <Empty>No such session: it was closed, or ended a while ago.</Empty>
      </div>
    )
  }
  return <SessionTerminal key={attach} session={data} onReattach={() => setAttach(attach + 1)} onEnded={() => void reload()} fill />
}
