import { useEffect } from 'react'
import { useCatalog } from '../../catalog'
import { API_KEYS, pathOf, settingsPages } from '../../route'
import { Page } from '../../primitives'
import { ApiKeys } from './api-keys'
import { KindPage } from './kind'
import { SettingsOverview } from './overview'

/**
 * Settings (route.ts, settingsPages), as claudication's: its own path an
 * overview of the extension kinds, each with how many are on; then a page
 * per kind, where each extension is switched on or off; then API keys.
 */
export default function Settings({ page }: { page: string }) {
  const catalog = useCatalog()
  const known = settingsPages(catalog.kindNames).find((p) => p.id === page)
  // A page this pipelette has not got lands on the overview.
  const missing = page !== '' && known === undefined
  useEffect(() => {
    if (!missing) return
    // In place of the page that is not: no step of history to go back to.
    window.history.replaceState(null, '', pathOf('settings'))
    window.dispatchEvent(new PopStateEvent('popstate'))
  }, [missing])
  if (page === '' || known === undefined) return <SettingsOverview />
  if (page === API_KEYS) {
    return (
      <Page>
        <ApiKeys />
      </Page>
    )
  }
  return <KindPage kind={known.kind ?? ''} label={known.label} />
}
