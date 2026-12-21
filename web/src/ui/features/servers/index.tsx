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
 * The servers (claudication's clients list): each its bindings and the
 * protocol that answers on them. Adding one opens the editor; a row opens
 * its Overview, where everything about it is changed.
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
  const running = servers.filter((s) => s.running).length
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
              A server is a protocol on one or more bindings, a port on an interface each: telnet on 23, SSH on 22… It is
              four choices: protocol, bindings, terminal and application (the last two only where its connections are
              terminal sessions). Open one: its Overview changes any of them, the protocol too, each part in a dialog. A
              change applies at once, closing its open connections.
            </p>
            <p>The switch opens or closes a server without forgetting it.</p>
          </>
        }
      >
        <ErrorBanner error={error} className="mb-4" />
        {loading ? (
          <Loading />
        ) : servers.length === 0 ? (
          <Empty>No servers yet. New server, above: a protocol and a binding, and it answers at once.</Empty>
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
                      {s.failed || s.view.state === 'partial' ? (
                        <span className={s.failed ? 'text-error' : 'text-warning'}> · {s.view.error}</span>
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

/** The port of a server's first binding: the bound one while it runs, else the one set. */
function portOf(s: Server): number {
  const p = s.endpoint.address.portNumber
  return Number.isNaN(p) ? Number.MAX_SAFE_INTEGER : p
}

function byPort(a: Server, b: Server): number {
  return portOf(a) - portOf(b) || a.name.localeCompare(b.name)
}

/**
 * Its bindings' ports, first in its row, so the list reads as the ports in
 * use: the first leads (the list is sorted by it), the others under it;
 * one that is not open is greyed. Each binding in full is on hover.
 */
function PortBadge({ server: s }: { server: Server }) {
  const eps = s.endpoints
  const ports = eps.map((e) => e.address.port)
  return (
    <span
      className="flex w-12 shrink-0 flex-col items-end font-mono text-sm tabular-nums"
      title={`${ports.length === 1 ? 'Binding' : 'Bindings'}: ${eps.map((e) => e.address.label).join(', ')}`}
    >
      {eps.map((e, i) => (
        <span
          key={i}
          className={`${i > 0 ? 'text-xs ' : ''}${s.running && e.error === '' ? 'text-on-surface' : 'text-on-surface-variant'}`}
        >
          {e.address.port}
        </span>
      ))}
    </span>
  )
}
