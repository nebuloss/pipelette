import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import { KIND } from '../../domain/catalog'
import { clientHost, proxyTargets, type ProxyTarget, type Server } from '../../domain/server'
import { useLoader } from '../../hooks'
import { serverHref } from '../../route'
import { Card, Chip, CopyButton, ErrorState, InlineLink, KeyValue, Loading, Muted, Section, Stack } from '../../primitives'
import { POLL_MS } from './parts'

/**
 * A proxy server's Overview card (a protocol with server.proxy): how its
 * tunnels work, the servers they reach now, and the client setting to copy.
 * Every proxy works the same way (server.Reach); only the client's proxy
 * type and a note come from the protocol.
 */
export function ProxyCard({ server: s }: { server: Server }) {
  const catalog = useCatalog()
  const meta = catalog.extension(KIND.protocol, s.view.proto)?.proxy
  const { data, error, loading, reload } = useLoader((signal) => api.servers.list(signal), { every: POLL_MS })
  if (meta === undefined) return null
  const targets = data === null ? [] : proxyTargets(s, data)
  const running = targets.filter((t) => t.running)
  // The example leads to a server a terminal opens on if there is one.
  const example = running.find((t) => catalog.extension(KIND.protocol, t.server.view.proto)?.opensTerminal === true) ?? running[0]
  const unused = s.unusedAccounts(catalog)
  const signsIn = catalog.accountType(s.view.proto) !== undefined && unused === null
  const { host, guessed } = clientHost(s, window.location.hostname)
  const port = s.endpoint.address.port
  const setting = [
    `Proxy type: ${meta.client_type}`,
    `Proxy hostname: ${host}`,
    `Port: ${port}`,
    `Username and password: ${signsIn ? 'one of its accounts' : 'none'}`,
  ].join('\n')

  return (
    <Card
      title="Where it leads"
      info={
        <>
          <p>The host name the client asks for is only logged: the port alone picks the server.</p>
          <p>Every tunnel is in this server's Connections, with the server it reached.</p>
        </>
      }
    >
      <Stack gap={5}>
        <p className="m-0 text-sm leading-relaxed text-on-surface">
          A client set to use this proxy asks for a host and a port; pipelette connects it to its own server on that port,
          whatever the host. Nothing outside pipelette is reached.
        </p>
        {s.view.state !== 'running' && <Muted>This proxy is not running: nothing goes through it until it is switched on.</Muted>}

        <Section title="Reachable through it">
          {data === null ? (
            loading ? <Loading /> : <ErrorState message={error} onRetry={() => void reload()} />
          ) : targets.length === 0 ? (
            <Muted>No other server yet: add one, and it is reachable here by its port.</Muted>
          ) : (
            <ul className="m-0 flex list-none flex-col gap-1 p-0">
              {targets.map((t) => (
                <TargetRow key={t.server.id} target={t} />
              ))}
            </ul>
          )}
        </Section>

        <Section title="In the client">
          <Stack gap={3}>
            <Muted>In PuTTY: Connection, then Proxy. Other clients have the same settings under their own names.</Muted>
            <KeyValue
              items={[
                ['Proxy type', meta.client_type],
                [
                  'Proxy hostname',
                  <>
                    <span className="font-mono">{host}</span>
                    {guessed && <Muted as="span" size="xs"> (this page's host; any address of this machine works)</Muted>}
                  </>,
                ],
                ['Port', <span className="font-mono">{port}</span>],
                [
                  'Username, password',
                  signsIn ? 'one of its accounts' : 'none needed: nobody is asked to sign in',
                ],
              ]}
            />
            <div>
              <CopyButton value={setting} label="Copy these settings" />
            </div>
            <p className="m-0 text-sm leading-relaxed text-on-surface">
              {example !== undefined ? (
                <>
                  Then connect to any host name, port <span className="font-mono">{example.port}</span>: for example{' '}
                  <span className="font-mono">anyhost:{example.port}</span> opens {example.server.name}, the{' '}
                  {catalog.protocolTitle(example.server.view.proto)} server.
                </>
              ) : (
                <>Then connect to any host name, on the port of the server to reach.</>
              )}
            </p>
            {meta.note !== undefined && meta.note !== '' && <Muted>{meta.note}</Muted>}
          </Stack>
        </Section>
      </Stack>
    </Card>
  )
}

/** One server a tunnel can reach: its port, its name (a link), its protocol; greyed while not running. */
function TargetRow({ target: t }: { target: ProxyTarget }) {
  const catalog = useCatalog()
  return (
    <li className={`flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md3-m bg-surface-lowest px-3 py-2 text-sm ${t.running ? '' : 'opacity-60'}`}>
      <span className="w-14 shrink-0 font-mono tabular-nums text-on-surface">{t.port}</span>
      <InlineLink href={serverHref(t.server.uid)}>{t.server.name}</InlineLink>
      <span className="text-on-surface-variant">{catalog.protocolTitle(t.server.view.proto)}</span>
      {!t.running && (
        <span className="ml-auto">
          <Chip>not running</Chip>
        </span>
      )}
    </li>
  )
}
