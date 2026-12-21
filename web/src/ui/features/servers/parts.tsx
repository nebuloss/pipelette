import { useEffect, useState } from 'react'
import { api, type ListenerView } from '../../../api/client'
import type { Server } from '../../domain/server'
import { useAction } from '../../hooks'
import { Chip, Switch, Tip } from '../../primitives'

/** How often the server screens read again, so states and connections stay current. */
export const POLL_MS = 5000

/** A server's state, as a chip; a failure carries its reason on hover. */
export function StateChip({ server: s }: { server: Server }) {
  const chip = <Chip tone={s.tone}>{s.stateLabel}</Chip>
  return s.view.error !== undefined && s.view.error !== '' ? <Tip tip={s.view.error}>{chip}</Tip> : chip
}

/**
 * A server's on/off switch, the same in its list row and its page's header
 * (claudication's client EnableSwitch). Off, it is kept but closed, with its
 * connections; on, it opens again.
 */
export function EnableSwitch({ view, onChanged }: { view: ListenerView; onChanged: (v: ListenerView) => void }) {
  const [on, setOn] = useState(view.enabled)
  useEffect(() => setOn(view.enabled), [view.enabled])
  const { busy, error, run } = useAction()
  const flip = async (v: boolean) => {
    setOn(v)
    const ok = await run('switch', async () => onChanged(await api.servers.setEnabled(view.id, v)))
    if (!ok) setOn(!v)
  }
  return (
    <Tip tip={error || (on ? 'Open: switch off to close it and its connections' : 'Closed: switch on to open it')}>
      <Switch checked={on} onChange={(v) => void flip(v)} label={`Open ${view.name}`} disabled={busy !== ''} quiet />
    </Tip>
  )
}

/** "3 open", with the totals on hover. */
export function ConnFigures({ view: v }: { view: ListenerView }) {
  if (v.state !== 'running' && v.state !== 'partial') return null
  return (
    <Tip tip={`${v.total} accepted since it started${v.refused > 0 ? `, ${v.refused} refused over the limit` : ''}`}>
      <span className="tabular-nums">
        <span className="text-on-surface-variant">open</span> {v.conns}
        {v.refused > 0 && <span className="text-warning"> · {v.refused} refused</span>}
      </span>
    </Tip>
  )
}
