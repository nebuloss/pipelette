import { api } from '../../../api/client'
import type { NetInterface } from '../../../api/types'
import type { Catalog } from '../../domain/catalog'
import { useLoader } from '../../hooks'
import { SERVER_DEFAULTS, type ServerDraft } from '../../domain/server'
import { Card, Field, Muted, Note, Select, type SelectOption, Stack } from '../../primitives'
import { OptionsForm } from '../options'
import { PortStatus, usePortCheck } from './port-check'

/**
 * A server's settings, as cards: its address, its protocol's own settings
 * and its connections (max at once, the transport's settings). Every
 * change goes through the draft (ServerDraft), which the page saves. Its
 * emulation is not here: the emulation settings dialog changes it.
 */
export function ServerEditor({
  draft,
  onChange,
  catalog,
  accounts,
  stored,
}: {
  draft: ServerDraft
  onChange: (d: ServerDraft) => void
  catalog: Catalog
  accounts: readonly string[]
  /** The server as saved: its own port is not taken from its point of view. */
  stored: { uid: string; addr: string }
}) {
  const proto = draft.protocol(catalog)
  const addr = draft.address
  const interfaces = useLoader((signal) => api.status.interfaces(signal)).data ?? []
  const addrProblem = draft.plain.port === '' ? '' : addr.problem()
  const port = usePortCheck(addr, stored.uid, draft.proto)

  return (
    <>
      <Card title="Address">
        <Stack gap={4}>
          {/* No name here: it is renamed in the page's header, where it is read. */}
          <div className="flex flex-wrap gap-4">
            <div className="w-full sm:w-40">
              <Field label="Port" type="number" value={draft.plain.port} onChange={(port) => onChange(draft.with({ port }))} />
            </div>
            <div className="min-w-0 flex-1 basis-64">
              <Select
                label="Interface"
                value={draft.plain.host}
                options={interfaceOptions(interfaces, draft.plain.host)}
                onChange={(host) => onChange(draft.with({ host }))}
              />
              <p className="m-0 mt-1 px-4 text-xs text-on-surface-variant">
                {addr.allInterfaces
                  ? 'All interfaces: reachable from outside.'
                  : isLoopback(interfaces, draft.plain.host)
                    ? 'Loopback: reachable from this machine only.'
                    : 'Only through this interface.'}
              </p>
            </div>
          </div>
          {addrProblem !== '' && <Note tone="error">{addrProblem}</Note>}
          <PortStatus
            report={port}
            onUse={(p) => onChange(draft.with({ port: p }))}
            own={addr.toString() === stored.addr}
          />
          {addr.privileged && (port === null || port.error === '') && (
            <Note>
              Port {addr.port} is below 1024: pipelette opens it only with the right to (root, or
              CAP_NET_BIND_SERVICE). Without, the server is saved and shows why it did not open.
            </Note>
          )}
        </Stack>
      </Card>
      <Card title={`${proto?.title ?? draft.proto} settings`}>
        <OptionsForm
          model={draft.protoOptions}
          onChange={(m) => onChange(draft.withProtoOptions(m))}
          accounts={accounts}
          empty="This protocol has no settings."
        />
      </Card>
      <Card title="Connection">
        <Stack gap={4}>
          <Muted>How many at once, and how they are accepted ({draft.transport.toUpperCase()}). Rarely changed.</Muted>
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
          {/* No transport choice: a server keeps the one it was made with;
              only its settings, such as keep-alive or the TLS versions. */}
          <OptionsForm model={draft.transportOptions} onChange={(m) => onChange(draft.withTransportOptions(m))} />
        </Stack>
      </Card>
    </>
  )
}

/**
 * The interface choice: all interfaces (the default, reachable from
 * outside), or one interface by name, listened on at its address (its IPv4
 * one when it has one). An address set before, or by hand, that no
 * interface has any more stays listed, so it is not lost.
 */
export function interfaceOptions(ifs: NetInterface[], host: string): SelectOption[] {
  const opts: SelectOption[] = [{ value: '', label: 'All interfaces', hint: 'reachable from outside' }]
  const wildcard = host === '0.0.0.0' || host === '::'
  if (wildcard) opts.push({ value: host, label: 'All interfaces', hint: 'as set before' })
  for (const i of ifs) {
    const at = i.addrs[0]
    if (at === undefined) continue
    opts.push({ value: at, label: i.name, hint: i.loopback ? 'this machine only' : i.up ? at : `${at}, down` })
  }
  if (host !== '' && !wildcard && !opts.some((o) => o.value === host)) {
    const owner = ifs.find((i) => i.addrs.includes(host))
    opts.push({ value: host, label: owner !== undefined ? owner.name : host, hint: owner !== undefined ? host : 'on no interface now' })
  }
  return opts
}
export function isLoopback(ifs: NetInterface[], host: string): boolean {
  return ifs.some((i) => i.loopback && i.addrs.includes(host)) || host === 'localhost'
}
