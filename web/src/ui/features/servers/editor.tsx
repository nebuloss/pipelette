import type { ReactNode } from 'react'
import type { Catalog } from '../../domain/catalog'
import { SUGGESTED_MAX_CONNS, type ServerDraft } from '../../domain/server'
import { shapeProtocolField } from '../../domain/server-terminal'
import { pathOf } from '../../route'
import { Card, Field, InlineLink, Muted, Overline, Segmented, Stack } from '../../primitives'
import { Advanced, OptionsForm } from '../options'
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
          <Muted>How they are accepted ({draft.transport.toUpperCase()}), and how many at once. Rarely changed.</Muted>
          {/* No transport choice: a server keeps the one it was made with;
              only its settings, such as keep-alive or the TLS versions. */}
          <OptionsForm model={draft.transportOptions} onChange={(m) => onChange(draft.withTransportOptions(m))} />
          <Advanced count={1} set={draft.plain.maxConns.trim() === '' ? 0 : 1}>
            <MaxConnsField draft={draft} onChange={onChange} />
          </Advanced>
        </Stack>
      </Card>
    </>
  )
}

/**
 * Connections at most: none of its own (the global limit only, max_conns
 * 0), or a number. The global limit, in Settings, always applies.
 */
function MaxConnsField({ draft, onChange }: { draft: ServerDraft; onChange: (d: ServerDraft) => void }) {
  const own = draft.plain.maxConns.trim() !== ''
  return (
    <div>
      <Stack gap={2}>
        <Overline as="h3">Connections at most</Overline>
        <Segmented
          label="Connections at most"
          value={own ? 'own' : 'none'}
          onChange={(v) => onChange(draft.with({ maxConns: v === 'own' ? String(SUGGESTED_MAX_CONNS) : '' }))}
          options={[
            { id: 'none', label: 'No limit of its own', content: 'No limit of its own' },
            { id: 'own', label: 'A number', content: 'A number' },
          ]}
        />
        {own && (
          <div className="w-full sm:w-56">
            <Field
              label="Connections at most"
              type="number"
              value={draft.plain.maxConns}
              onChange={(maxConns) => onChange(draft.with({ maxConns }))}
            />
          </div>
        )}
      </Stack>
      <p className="m-0 mt-1 px-4 text-xs leading-relaxed text-on-surface-variant">
        This server's connections at once; more are refused, and counted. The global limit, every server together (
        <InlineLink href={pathOf('settings')}>Settings</InlineLink>, Limits), always applies as well. A limit of its own
        tests how a client handles a refusal, or keeps a client's reconnect loop from taking every place.
      </p>
    </div>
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
