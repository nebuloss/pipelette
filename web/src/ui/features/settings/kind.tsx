import { useState } from 'react'
import { api, type ListenerView } from '../../../api/client'
import { useCatalog, useCatalogReplace } from '../../catalog'
import type { Extension } from '../../domain/catalog'
import { useAction } from '../../hooks'
import { Card, Chip, ErrorBanner, Page, Stack, Switch, Tip, tile, useConfirm } from '../../primitives'
import { SpecChips } from '../options'
import { KIND_ABOUT, STOPS_SERVERS } from './about'

/** The servers that use an extension of a kind that makes them up. */
function users(servers: ListenerView[], kind: string, name: string): ListenerView[] {
  return servers.filter(
    (s) =>
      (kind === 'protocol' && s.proto === name) ||
      (kind === 'backend' && s.backend === name),
  )
}

/**
 * /settings/<kind>: one kind's extensions (`pipelette list`), each with its
 * summary, maturity, the documents it implements, and its switch. The
 * switch answers the new catalog, which every screen then reads.
 */
export function KindPage({ kind, label }: { kind: string; label: string }) {
  const catalog = useCatalog()
  const list = catalog.kind(kind)
  const on = list.filter((e) => e.on).length
  const stops = STOPS_SERVERS.includes(kind)
  return (
    <Page>
      <Card
        title={label}
        aside={
          <Chip tone={on < list.length ? 'warn' : 'neutral'}>
            <span className="tabular-nums">
              {on} on / {list.length}
            </span>
          </Chip>
        }
        info={
          <>
            {KIND_ABOUT[kind] !== undefined && <p>{KIND_ABOUT[kind]}</p>}
            <p>Turned off, one is no longer offered anywhere in this UI.</p>
            {stops ? (
              <p>
                Turning one off stops the servers that use it, at once: they show as failed, with why, until it is turned
                on again or they are changed to use another.
              </p>
            ) : (
              <p>A switch applies to the next session: those open now keep what they started with.</p>
            )}
          </>
        }
      >
        <Stack gap={2} as="ul">
          {list.map((e) => (
            <ExtensionRow key={e.name} ext={e} stops={stops} />
          ))}
        </Stack>
      </Card>
    </Page>
  )
}

function ExtensionRow({ ext, stops }: { ext: Extension; stops: boolean }) {
  const replace = useCatalogReplace()
  const confirm = useConfirm()
  const { busy, error, run } = useAction()
  // Moves at once, and back if the switch fails.
  const [shown, setShown] = useState<boolean | null>(null)
  const checked = shown ?? ext.on
  const titled = ext.title !== ext.name

  const write = async () => replace(await api.status.setExtension(ext.kind, ext.name, !ext.on))

  const flip = async (v: boolean) => {
    if (!v && stops) {
      // Ask first only when servers would stop.
      let using: ListenerView[] = []
      const read = await run('read', async () => {
        using = users(await api.servers.list(), ext.kind, ext.name)
      })
      if (!read) return
      const running = using.filter((s) => s.enabled)
      if (running.length > 0) {
        await confirm({
          title: `Turn off ${ext.title}?`,
          confirmLabel: `Turn off and stop ${running.length === 1 ? 'it' : `${running.length} servers`}`,
          tone: 'danger',
          body: (
            <div className="flex flex-col gap-3">
              <p className="m-0">
                {running.length === 1 ? 'This server uses it, and stops' : `These ${running.length} servers use it, and stop`} at once,
                their connections closed. Each shows as failed (“{ext.kind} {ext.name} is turned off in Settings”) until it
                is turned on again.
              </p>
              <ul className="m-0 list-disc pl-5">
                {running.map((s) => (
                  <li key={s.id}>
                    <span className="font-medium text-on-surface">{s.name}</span> <span className="font-mono text-xs">{(s.addrs ?? [s.addr]).join(", ")}</span>
                    {s.conns > 0 && ` · ${s.conns} open now`}
                  </li>
                ))}
              </ul>
            </div>
          ),
          action: write,
        })
        return
      }
    }
    setShown(v)
    await run('switch', write)
    setShown(null)
  }

  return (
    <li className={`${tile} flex flex-wrap items-center gap-x-4 gap-y-1.5 px-4 py-3 ${checked ? '' : 'opacity-80'}`}>
      <Tip tip={checked ? `On: switch off to stop offering and using ${ext.name}` : `Off: switch on to use ${ext.name} again`}>
        <Switch checked={checked} onChange={(v) => void flip(v)} label={`${ext.name} on`} disabled={busy !== ''} quiet />
      </Tip>
      <div className="min-w-0 flex-1 basis-64">
        {/* Its title where it has one (a protocol's, an emulation's), then
            the name the API and pipelette.yaml use. Off is the switch's to
            say, and the row's dimming. */}
        <div className="flex flex-wrap items-center gap-2">
          {titled && <span className="text-sm font-medium text-on-surface">{ext.title}</span>}
          <span className={`font-mono text-sm ${titled ? 'text-on-surface-variant' : 'font-medium text-on-surface'}`}>
            {ext.name}
          </span>
        </div>
        {/* A protocol is said by its name: its one-line description only
            repeated it (2026-12-14). */}
        {ext.kind !== 'protocol' && <div className="text-sm text-on-surface-variant">{ext.summary}</div>}
      </div>
      <SpecChips ext={ext} />
      {error !== '' && (
        <div className="basis-full">
          <ErrorBanner error={error} />
        </div>
      )}
    </li>
  )
}
