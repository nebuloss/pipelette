import type { Catalog } from '../../domain/catalog'
import { SERVER_DEFAULTS, type ServerDraft } from '../../domain/server'
import { Card, Field, Muted, Note, Select, Stack, Switch, tile, type SelectOption } from '../../primitives'
import { ExtensionSelect, OptionsForm } from '../options'

/**
 * A server's settings, as cards: its type, its address, its protocol's own
 * settings, the session it opens, and the connection under it. Every change
 * goes through the draft (ServerDraft), which the page saves.
 */
export function ServerEditor({
  draft,
  onChange,
  catalog,
  accounts,
  creating,
}: {
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  catalog: Catalog
  accounts: readonly string[]
  /** A new server: its Enabled switch is in the form rather than in the header. */
  creating: boolean
}) {
  const proto = draft.protocol(catalog)
  const addr = draft.address
  const addrProblem = draft.plain.port === '' ? '' : addr.problem()
  const terminals: SelectOption[] = catalog.terminals.map((t) => ({
    value: t.name,
    label: t.name,
    hint: t.summary,
  }))
  if (!terminals.some((t) => t.value === draft.plain.term)) {
    terminals.push({ value: draft.plain.term, label: `${draft.plain.term} (not built in)`, disabled: true })
  }

  return (
    <>
      <Card title="Type" info={<p>The protocol it speaks. Changing it starts the protocol&rsquo;s settings afresh.</p>}>
        <ExtensionSelect
          label="Protocol"
          value={draft.proto}
          extensions={catalog.protocols}
          onChange={(name) => onChange(draft.withProto(name, catalog))}
        />
      </Card>

      <Card title="Address">
        <Stack gap={4}>
          <div>
            <Field label="Name" value={draft.plain.name} onChange={(name) => onChange(draft.with({ name }))} autoFocus={creating} />
            <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
              How logs and this page call it. No spaces.
              {draft.plain.name.trim() === '' && addr.port !== '' ? ` Empty: ${draft.defaultName}.` : ''}
            </p>
          </div>
          <div className="flex flex-wrap gap-4">
            <div className="min-w-0 flex-1 basis-64">
              <Field label="Host" value={draft.plain.host} onChange={(host) => onChange(draft.with({ host }))} mono />
              <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
                Empty: every interface. Or an address of this machine: 127.0.0.1, ::1.
              </p>
            </div>
            <div className="w-full sm:w-40">
              <Field label="Port" type="number" value={draft.plain.port} onChange={(port) => onChange(draft.with({ port }))} />
            </div>
          </div>
          {addrProblem !== '' && <Note tone="error">{addrProblem}</Note>}
          {addr.privileged && (
            <Note>
              Port {addr.port} is below 1024: pipelette opens it only with the right to (root, or
              CAP_NET_BIND_SERVICE). Without, the server is saved and shows why it did not open.
            </Note>
          )}
          {creating && (
            <div className={`${tile} px-4 py-3`}>
              <Switch
                checked={draft.plain.enabled}
                onChange={(enabled) => onChange(draft.with({ enabled }))}
                label="Open it once created"
              />
            </div>
          )}
        </Stack>
      </Card>

      <Card title={`${proto?.name ?? draft.proto} settings`}>
        <OptionsForm
          model={draft.protoOptions}
          onChange={(m) => onChange(draft.withProtoOptions(m))}
          accounts={accounts}
          empty="This protocol has no settings."
        />
      </Card>

      <Card
        title="Session"
        info={<p>Where a connection lands once signed in (its backend), where the protocol has a session.</p>}
      >
        <Stack gap={4}>
          <ExtensionSelect
            label="Lands in"
            value={draft.backend}
            extensions={catalog.backends}
            onChange={(name) => onChange(draft.withBackend(name, catalog))}
            none={{ label: "Account's own", hint: 'where each account lands (the shell unless it says otherwise)' }}
          />
          {draft.backend !== '' && (
            <div className="border-l-2 border-outline-variant pl-4">
              <OptionsForm
                model={draft.backendOptions}
                onChange={(m) => onChange(draft.withBackendOptions(m))}
                accounts={accounts}
                empty={`${draft.backend} has no settings.`}
              />
            </div>
          )}
          <div className="flex flex-wrap gap-4">
            <div className="min-w-0 flex-1 basis-64">
              <Select
                label="Terminal type"
                value={draft.plain.term}
                onChange={(term) => onChange(draft.with({ term }))}
                options={terminals}
              />
              <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
                The TERM used when the client sends none. Default: {SERVER_DEFAULTS.term}.
              </p>
            </div>
            <div className="w-full sm:w-56">
              <Field
                label="Max connections"
                type="number"
                value={draft.plain.maxConns}
                onChange={(maxConns) => onChange(draft.with({ maxConns }))}
              />
              <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
                At once; more are refused. 0: {SERVER_DEFAULTS.maxConns}.
              </p>
            </div>
          </div>
        </Stack>
      </Card>

      <Card title="Connection">
        <Stack gap={4}>
          <Muted>How connections are accepted, under the protocol. Rarely changed.</Muted>
          <ExtensionSelect
            label="Transport"
            value={draft.transport}
            extensions={catalog.transports}
            onChange={(name) => onChange(draft.withTransport(name, catalog))}
          />
          <OptionsForm model={draft.transportOptions} onChange={(m) => onChange(draft.withTransportOptions(m))} />
        </Stack>
      </Card>
    </>
  )
}
