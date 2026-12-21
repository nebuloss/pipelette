import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { NEW_SERVER_HREF, navigate, pathOf, serverHref } from '../../route'
import { useState } from 'react'
import { NewServer } from './new-server'
import {
  AddButton,
  Card,
  Chip,
  Empty,
  ErrorBanner,
  Freshness,
  ListRow,
  ListSummary,
  ListToolbar,
  Loading,
  Page,
  Stack,
} from '../../primitives'
import { ConnFigures, EnableSwitch, POLL_MS, StateChip } from './parts'

/**
 * The servers (claudication's clients list): each an address and the
 * protocol that answers on it. Adding one opens the editor; a row opens its
 * page, where everything about it is changed.
 */
export default function Servers({ adding: deepLinked = false }: { adding?: boolean }) {
  const catalog = useCatalog()
  // /servers/new opens the list with the dialog: a link to adding one works.
  const [adding, setAdding] = useState(deepLinked)
  const closeAdding = () => {
    setAdding(false)
    if (window.location.pathname === NEW_SERVER_HREF) navigate(pathOf('servers'))
  }
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.servers.list(signal), {
    every: POLL_MS,
  })
  // By port, so the ports used, and the gaps between them, read down the list.
  const servers = (data ?? []).map((v) => new Server(v)).sort(byPort)
  const running = servers.filter((s) => s.view.state === 'running').length
  const conns = servers.reduce((n, s) => n + s.view.conns, 0)

  return (
    <Page>
      {adding && <NewServer onClose={closeAdding} />}
      <ListToolbar action={<AddButton onClick={() => setAdding(true)}>New server</AddButton>}>
        {servers.length > 0 && (
          <ListSummary>
            {running} of {servers.length} running · {conns} open
          </ListSummary>
        )}
        <Freshness updatedAt={updatedAt} refreshing={refreshing} every={POLL_MS} />
      </ListToolbar>

      <Card
        info={
          <>
            <p>
              A server is a protocol on an address: telnet on port 23, SSH on 22… It is four choices: protocol, port,
              terminal and application; its protocol is kept once it is made. Open one to change the rest, its settings and accounts. A change applies at once,
              closing its open connections.
            </p>
            <p>The switch opens or closes a server without forgetting it.</p>
          </>
        }
      >
        <ErrorBanner error={error} className="mb-4" />
        {loading ? (
          <Loading />
        ) : servers.length === 0 ? (
          <Empty>No servers yet. New server, above: a protocol and a port, and it answers at once.</Empty>
        ) : (
          <Stack gap={2} as="ul">
            {servers.map((s) => (
              <li key={s.id}>
                <ListRow
                  href={serverHref(s.uid)}
                  leading={<PortBadge server={s} />}
                  title={s.name}
                  subtitle={
                    <>
                      {s.where}
                      {s.failed ? (
                        <span className="text-error"> · {s.view.error}</span>
                      ) : (
                        s.forcedBackend !== '' && <> · application: {catalog.emulationTitle(s.forcedBackend)} for everyone</>
                      )}
                    </>
                  }
                  chips={
                    <>
                      <Chip>{catalog.protocolTitle(s.view.proto)}</Chip>
                      <StateChip server={s} />
                    </>
                  }
                  meters={<ConnFigures view={s.view} />}
                  actions={<EnableSwitch view={s.view} onChanged={() => void reload()} />}
                />
              </li>
            ))}
          </Stack>
        )}
      </Card>
    </Page>
  )
}

/** The port a server holds: the bound one while it runs, else the one set. */
function portOf(s: Server): number {
  const p = s.endpoint.address.portNumber
  return Number.isNaN(p) ? Number.MAX_SAFE_INTEGER : p
}

function byPort(a: Server, b: Server): number {
  return portOf(a) - portOf(b) || a.name.localeCompare(b.name)
}

/** Its port, first in its row, so the list reads as the ports in use. */
function PortBadge({ server: s }: { server: Server }) {
  const port = s.endpoint.address.port
  return (
    <span
      className={`w-12 shrink-0 text-right font-mono text-sm tabular-nums ${s.view.state === 'running' ? 'text-on-surface' : 'text-on-surface-variant'}`}
      title={`Port ${port}`}
    >
      {port}
    </span>
  )
}
