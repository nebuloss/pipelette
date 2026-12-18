import { useState } from 'react'
import { api } from '../../../api/client'
import { useCatalog } from '../../catalog'
import type { Catalog } from '../../domain/catalog'
import type { Server } from '../../domain/server'
import { Button, Card } from '../../primitives'
import { EmulationModal, EmulationSummary, type EmulationPlace } from '../emulation'

/** A server's place: '' is each account's own; its terminal type is always set, offered or forced. */
export function serverPlace(server: Server, catalog: Catalog): EmulationPlace {
  const fallback = catalog.emulationTitle('').toLowerCase()
  return {
    proto: server.view.proto,
    // Without accounts there is no account's own to defer to.
    none:
      catalog.accountType(server.view.proto) !== undefined
        ? { label: "Account's own", hint: `each account's emulation (${fallback} unless it says otherwise)` }
        : { label: `Default (${fallback})`, hint: 'what a session that names nothing else gets' },
    forceable: true,
    charset: {},
  }
}

/**
 * A server's Emulation card: what its sessions get, read only, and the
 * "Emulation settings" button opening the dialog that changes it, on its
 * Overview.
 */
export function ServerEmulationCard({
  server,
  accounts,
  onSaved,
}: {
  server: Server
  /** The server's account names, for a setting that names one. */
  accounts: readonly string[]
  /** Read the server again after a save. */
  onSaved: () => void
}) {
  const catalog = useCatalog()
  const [open, setOpen] = useState(false)
  const place = serverPlace(server, catalog)
  const draft = server.landingDraft(catalog)
  const conns = server.view.conns
  return (
    <Card
      title="Emulation"
      aside={
        <Button variant="filled" icon="advanced" onClick={() => setOpen(true)}>
          Emulation settings
        </Button>
      }
    >
      <EmulationSummary catalog={catalog} place={place} draft={draft} />
      {open && (
        <EmulationModal
          catalog={catalog}
          place={place}
          initial={draft}
          accounts={accounts}
          onClose={() => setOpen(false)}
          onSave={async (d) => {
            await api.servers.update(server.uid, server.withLanding(d))
            onSaved()
          }}
          saveNote={`Saving restarts the server${conns > 0 ? ` and closes its ${conns} open connection${conns === 1 ? '' : 's'}` : ''}.`}
        />
      )}
    </Card>
  )
}
