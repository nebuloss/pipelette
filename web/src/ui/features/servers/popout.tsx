import { useEffect, useState } from 'react'
import { Empty, Loading } from '../../primitives'
import { SessionTerminal, useSessionTarget } from './sessions'

/**
 * /popout/terminal/<id>: one session alone, filling a window of its own (a
 * session's "Open in a window"): an admin terminal to use, or any session
 * to watch. The window closes itself once the session ends.
 */
export default function TerminalPopout({ id }: { id: string }) {
  const { target, loading } = useSessionTarget(id)
  const [round, setRound] = useState(0)

  const title = target?.title
  useEffect(() => {
    if (title !== undefined) document.title = `${title} · pipelette`
  }, [title])

  if (target === null) {
    if (loading) return <Loading />
    return (
      <div className="p-6">
        <Empty>This session has ended.</Empty>
      </div>
    )
  }
  return <SessionTerminal key={round} target={target} onReattach={() => setRound(round + 1)} onEnded={() => window.setTimeout(() => window.close(), 1200)} fill />
}
