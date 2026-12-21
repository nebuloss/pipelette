import { useState } from 'react'
import { api } from '../../../api/client'
import { useAction, useLoader } from '../../hooks'
import { Actions, Button, Card, ErrorBanner, Field, Muted, Stack } from '../../primitives'
import { POLL_MS } from '../servers/parts'

/** The global limit's range (model.CheckMaxConnsAll). */
const MAX_CONNS_ALL = 100_000

/** What is wrong with a global limit typed, '' when nothing. */
function maxConnsProblem(text: string): string {
  const t = text.trim()
  if (!/^\d+$/.test(t) || Number(t) < 1 || Number(t) > MAX_CONNS_ALL) {
    return `A whole number from 1 to ${MAX_CONNS_ALL.toLocaleString()}.`
  }
  return ''
}

/**
 * Settings' Limits: the connections at most of every server together,
 * with how many are open now; saved, it applies at once.
 */
export function LimitsCard() {
  const limits = useLoader((signal) => api.status.limits(signal), { every: POLL_MS })
  const [text, setText] = useState<string | null>(null)
  const save = useAction()
  const stored = limits.data?.max_conns
  const value = text ?? (stored === undefined ? '' : String(stored))
  const problem = text === null ? '' : maxConnsProblem(text)
  const changed = text !== null && text.trim() !== String(stored)
  const submit = () =>
    void save.run('save', async () => {
      const l = await api.status.setMaxConns(Number(value.trim()))
      limits.setData(l)
      setText(null)
    })
  return (
    <Card
      title="Limits"
      info={
        <>
          <p>
            Connections at most, all servers together: admin terminals and connections through a proxy count too. Over
            it, a connection is refused at once, logged and counted in its server's Refused.
          </p>
          <p>A server can have a limit of its own as well (its Settings, Connection, Advanced); both apply.</p>
          <p>Saved, it applies at once: lowered, the connections open stay, and new ones wait for room.</p>
        </>
      }
    >
      <Stack gap={3}>
        <ErrorBanner error={limits.error || save.error} />
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (changed && problem === '') submit()
          }}
          className="flex flex-wrap items-start gap-3"
        >
          <div className="w-full sm:w-64">
            <Field label="Connections at most, all servers together" type="number" value={value} onChange={setText} />
            <p className={`m-0 mt-1 px-4 text-xs ${problem !== '' ? 'text-error' : 'text-on-surface-variant'}`}>
              {problem !== '' ? problem : 'Default: 256.'}
            </p>
          </div>
          <Actions>
            <Button type="submit" disabled={!changed || problem !== ''} busy={save.busy === 'save'}>
              Save
            </Button>
            {changed && (
              <Button variant="text" onClick={() => setText(null)}>
                Cancel
              </Button>
            )}
          </Actions>
        </form>
        {limits.data !== null && (
          <Muted size="xs">
            <span className="tabular-nums">{limits.data.conns}</span> open now, of{' '}
            <span className="tabular-nums">{limits.data.max_conns}</span>.
          </Muted>
        )}
      </Stack>
    </Card>
  )
}
