import { useCatalog } from '../../catalog'
import { API_KEYS, pathOf, settingsPages } from '../../route'
import { ICON } from '../../primitives/icons'
import { Card, Chip, Page, openRow, follow } from '../../primitives'
import { KIND_ABOUT } from './about'
import { LimitsCard } from './limits'

/**
 * /settings: the extension kinds, each with how many of its extensions are
 * on, and API keys; each opens its page (the rail lists them too). Then the
 * global limits.
 */
export function SettingsOverview() {
  const catalog = useCatalog()
  const pages = settingsPages(catalog.kindNames)
  return (
    <Page>
      <Card
        title="Settings"
        info={
          <>
            <p>What this pipelette has built in, kind by kind: each extension can be turned off, and is then neither offered nor used.</p>
            <p>Turning off a protocol or a backend stops the servers that use it; the other kinds apply to the next session.</p>
          </>
        }
      >
        <ul className="m-0 grid list-none grid-cols-1 gap-2 p-0 sm:grid-cols-2 xl:grid-cols-3">
          {pages.map((p) => {
            const href = pathOf('settings', p.id)
            const list = p.kind !== undefined ? catalog.kind(p.kind) : []
            const on = list.filter((e) => e.on).length
            return (
              <li
                key={p.id}
                onClick={openRow(href)}
                className="state-layer flex cursor-pointer items-start gap-3 rounded-md3-l bg-surface-lowest px-4 py-3"
              >
                {p.icon !== undefined && (
                  <svg viewBox="0 0 24 24" aria-hidden className="mt-0.5 size-5 shrink-0 fill-current text-on-surface-variant">
                    <path d={ICON[p.icon]} />
                  </svg>
                )}
                <div className="min-w-0 flex-1">
                  <a href={href} onClick={follow(href)} className="block font-medium text-on-surface">
                    {p.label}
                  </a>
                  <span className="block text-xs text-on-surface-variant">
                    {p.id === API_KEYS
                      ? 'Tokens for agents and scripts to call the admin API.'
                      : (KIND_ABOUT[p.kind ?? ''] ?? '')}
                  </span>
                </div>
                {p.kind !== undefined && (
                  <Chip tone={on < list.length ? 'warn' : 'neutral'}>
                    <span className="tabular-nums">
                      {on} on / {list.length}
                    </span>
                  </Chip>
                )}
              </li>
            )
          })}
        </ul>
      </Card>
      <LimitsCard />
    </Page>
  )
}
