import { useCatalog } from '../catalog'
import { Card, Chip, Page, Stack, tile } from '../primitives'
import { SpecChips } from './options'

/** How each kind is headed, and what it is for. */
const KINDS: Record<string, { title: string; about: string }> = {
  protocol: { title: 'Protocols', about: 'What a server speaks: its type.' },
  transport: { title: 'Transports', about: 'How a server accepts connections, under its protocol.' },
  backend: { title: 'Backends', about: 'What a session gets once logged in.' },
  terminal: { title: 'Terminal types', about: 'The terminals the test screens know how to draw for.' },
  'telnet option': { title: 'Telnet options', about: 'The options the telnet server negotiates.' },
  'shell command': { title: 'Shell commands', about: 'The commands of the emulated shell.' },
  'test screen': { title: 'Test screens', about: 'The screens of the test menu.' },
}

/**
 * What this pipelette has built in, kind by kind (`pipelette list`): each
 * extension's summary, maturity and the documents it implements.
 */
export default function Extensions() {
  const catalog = useCatalog()
  return (
    <Page>
      {catalog.kindNames.map((kind) => {
        const k = KINDS[kind]
        const list = catalog.kind(kind)
        return (
          <Card
            key={kind}
            title={k?.title ?? kind}
            aside={<Chip>{list.length}</Chip>}
            info={k !== undefined ? <p>{k.about}</p> : undefined}
          >
            <Stack gap={2} as="ul">
              {list.map((e) => (
                <li key={e.name} className={`${tile} flex flex-wrap items-center gap-x-4 gap-y-1.5 px-4 py-3`}>
                  <div className="min-w-0 flex-1 basis-64">
                    <div className="font-mono text-sm font-medium text-on-surface">{e.name}</div>
                    <div className="text-sm text-on-surface-variant">{e.summary}</div>
                  </div>
                  <SpecChips ext={e} />
                </li>
              ))}
            </Stack>
          </Card>
        )
      })}
    </Page>
  )
}
