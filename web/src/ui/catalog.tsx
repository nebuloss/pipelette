import { createContext, useContext, useMemo, type ReactNode } from 'react'
import { api, type CatalogKind } from '../api/client'
import { Catalog } from './domain/catalog'
import { useLoader } from './hooks'
import { ErrorState, Loading } from './primitives'

type Value = { catalog: Catalog; replace: (kinds: CatalogKind[]) => void }

const CatalogContext = createContext<Value | null>(null)

/**
 * What this pipelette has built in, and what of it is turned off in
 * Settings: read once per sign-in, and replaced by the answer to a switch
 * (useCatalogReplace), so every screen, the rail's Settings pages included,
 * sees the change at once.
 */
export function CatalogProvider({ children }: { children: ReactNode }) {
  const { data, error, loading, reload, setData } = useLoader((signal) => api.status.catalog(signal))
  const value = useMemo(
    () => (data === null ? null : { catalog: new Catalog(data), replace: (kinds: CatalogKind[]) => setData(kinds) }),
    [data, setData],
  )
  if (value === null) {
    return (
      <div className="mx-auto max-w-md p-6">
        {loading ? <Loading>Reading what is built in…</Loading> : <ErrorState message={error} onRetry={() => void reload()} />}
      </div>
    )
  }
  return <CatalogContext.Provider value={value}>{children}</CatalogContext.Provider>
}

export function useCatalog(): Catalog {
  const c = useContext(CatalogContext)
  if (c === null) throw new Error('useCatalog needs a CatalogProvider above it')
  return c.catalog
}

/** Put a new catalog in place for the whole app: the answer to a switch in Settings. */
export function useCatalogReplace(): (kinds: CatalogKind[]) => void {
  const c = useContext(CatalogContext)
  if (c === null) throw new Error('useCatalogReplace needs a CatalogProvider above it')
  return c.replace
}
