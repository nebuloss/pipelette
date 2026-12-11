import { api } from '../../../api/client'
import { landingPhrase } from '../../domain/catalog'
import { Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { NEW_SERVER_HREF, navigate, serverHref } from '../../route'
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
export default function Servers() {
  const { data, error, loading, reload, refreshing, updatedAt } = useLoader((signal) => api.servers.list(signal), {
    every: POLL_MS,
  })
  const servers = (data ?? []).map((v) => new Server(v))
  const running = servers.filter((s) => s.view.state === 'running').length
  const conns = servers.reduce((n, s) => n + s.view.conns, 0)

  return (
    <Page>
      <ListToolbar action={<AddButton onClick={() => navigate(NEW_SERVER_HREF)}>New server</AddButton>}>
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
              A server is a protocol on an address: telnet on port 23, SSH on 22… Open one to change its type,
              address and settings; a change applies at once, closing its open connections.
            </p>
            <p>The switch opens or closes a server without forgetting it.</p>
          </>
        }
      >
        <ErrorBanner error={error} className="mb-4" />
        {loading ? (
          <Loading />
        ) : servers.length === 0 ? (
          <Empty>No servers. Add one above: a protocol, an address, and it answers at once.</Empty>
        ) : (
          <Stack gap={2} as="ul">
            {servers.map((s) => (
              <li key={s.id}>
                <ListRow
                  href={serverHref(s.id)}
                  title={s.name}
                  subtitle={
                    s.failed ? (
                      <span className="text-error">{s.view.error}</span>
                    ) : (
                      <>
                        {s.where}
                        {s.forcedBackend !== '' && <> · everyone lands in {landingPhrase(s.forcedBackend)}</>}
                      </>
                    )
                  }
                  chips={
                    <>
                      <Chip>{s.view.proto}</Chip>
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
