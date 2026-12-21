import type { ReactNode } from 'react'
import type { Catalog } from '../../domain/catalog'
import { SERVER_DEFAULTS, type ServerDraft } from '../../domain/server'
import { shapeProtocolField } from '../../domain/server-terminal'
import { Card, Field, Muted, Stack } from '../../primitives'
import { OptionsForm } from '../options'
import { ApplicationFields, PortFields, SETUP_SECTION, TerminalFields, type StoredAddrs } from './setup'

export { interfaceOptions, isLoopback } from './setup'

/**
 * A server's settings, as cards: its four choices first, in their order
 * (the protocol, kept; the port; the terminal; the application), then its
 * protocol's own settings and its connections (max at once, the
 * transport's settings). Every change goes through the draft
 * (ServerDraft), which the page saves. The four cards carry the ids the
 * Overview's Change links name.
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
  /** The server as saved: its own ports are not taken from its point of view. */
  stored: StoredAddrs
}) {
  const proto = draft.protocol(catalog)
  const title = proto?.title ?? draft.proto
  return (
    <>
      <Anchored id={SETUP_SECTION.protocol}>
        <Card title="Protocol">
          <Stack gap={2}>
            <div className="text-base text-on-surface">
              {title} <span className="text-sm text-on-surface-variant">over {draft.transport.toUpperCase()}</span>
            </div>
            {proto !== undefined && <Muted>{proto.summary}</Muted>}
            <Muted size="xs">A server keeps its protocol and transport: for another one, add another server.</Muted>
          </Stack>
        </Card>
      </Anchored>
      <Anchored id={SETUP_SECTION.port}>
        <Card title={draft.plain.addrs.length > 1 ? 'Ports' : 'Port'}>
          {/* No name here: it is renamed in the page's header, where it is read. */}
          <PortFields catalog={catalog} draft={draft} onChange={onChange} stored={stored} />
        </Card>
      </Anchored>
      <Anchored id={SETUP_SECTION.terminal}>
        <Card title="Terminal">
          <TerminalFields catalog={catalog} draft={draft} onChange={onChange} withCharset />
        </Card>
      </Anchored>
      <Anchored id={SETUP_SECTION.application}>
        <Card title="Application">
          <ApplicationFields catalog={catalog} draft={draft} onChange={onChange} accounts={accounts} withSettings />
        </Card>
      </Anchored>
      <Card title={`${title} settings`}>
        <OptionsForm
          model={draft.protoOptions}
          onChange={(m) => onChange(draft.withProtoOptions(m))}
          accounts={accounts}
          empty="This protocol has no settings."
          shape={(f) => shapeProtocolField(draft, f)}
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

/** A card the Overview's Change links scroll to, by id. */
function Anchored({ id, children }: { id: string; children: ReactNode }) {
  return (
    <div id={id} className="scroll-mt-4">
      {children}
    </div>
  )
}
