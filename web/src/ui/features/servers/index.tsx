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
  const servers = (data ?? []).map((v) => new Server(v))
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
              A server is a protocol on an address: telnet on port 23, SSH on 22… Its protocol is chosen when it is
              made; open one to change its address, settings, emulation and accounts. A change applies at once,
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
                  title={s.name}
                  subtitle={
                    s.failed ? (
                      <span className="text-error">{s.view.error}</span>
                    ) : (
                      <>
                        {s.where}
                        {s.forcedBackend !== '' && <> · emulation: {catalog.emulationTitle(s.forcedBackend)} for everyone</>}
                      </>
                    )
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
