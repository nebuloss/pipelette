import { createContext, useContext, useMemo, type ReactNode } from 'react'
import { api } from '../api/client'
import { Catalog } from './domain/catalog'
import { useLoader } from './hooks'
import { ErrorState, Loading } from './primitives'

const CatalogContext = createContext<Catalog | null>(null)

/**
 * What this pipelette has built in, read once per sign-in: it only changes
 * with the binary. Every screen below has it, so none waits for it again.
 */
export function CatalogProvider({ children }: { children: ReactNode }) {
  const { data, error, loading, reload } = useLoader((signal) => api.status.catalog(signal))
  const catalog = useMemo(() => (data === null ? null : new Catalog(data)), [data])
  if (catalog === null) {
    return (
      <div className="mx-auto max-w-md p-6">
        {loading ? <Loading>Reading what is built in…</Loading> : <ErrorState message={error} onRetry={() => void reload()} />}
      </div>
    )
  }
  return <CatalogContext.Provider value={catalog}>{children}</CatalogContext.Provider>
}

export function useCatalog(): Catalog {
  const c = useContext(CatalogContext)
  if (c === null) throw new Error('useCatalog needs a CatalogProvider above it')
  return c
}
