import type { AuthMethod } from '../../api/client'
import { KIND, OFF_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'

/** One entry of the protocol choice; the protocol, built in. */
export interface ProtocolItem extends CatalogItem {
  protocol: Extension
  /** For an IBM host: the telnet option ibm it sets ("3270", "5250"). */
  ibm?: string
}

/**
 * The IBM hosts offered beside the protocols: telnet serving only one
 * block mode (its option ibm), as its own entry, since one would look for
 * "3270" or "5250" rather than telnet. Their menu value is IBM_PREFIX and
 * the family.
 */
export const IBM_PREFIX = 'telnet+ibm'
const IBM_HOSTS = [
  { family: '3270', mode: 'tn3270', title: 'IBM 3270 host (TN3270)', keywords: ['3270', 'tn3270', 'tn3270e', 'mainframe', 'z/os', 'ebcdic'] },
  { family: '5250', mode: 'tn5250', title: 'IBM 5250 host (TN5250)', keywords: ['5250', 'tn5250', 'as/400', 'iseries', 'ibm i', 'ebcdic'] },
]

/** The heading of protocols whose group this UI does not know (a newer server). */
const OTHER_GROUP = 'Other'

/** How an account signs in, by method, as the details pane says it. */
const AUTH: Record<AuthMethod, string> = {
  password: 'password',
  publickey: 'SSH key',
}

/** What a protocol carries natively beyond the stream, as the details pane says it. */
const NATIVE: Record<string, string> = {
  record: 'lines edited by the terminal',
  form: 'block-mode forms',
}

/**
 * The protocol choice of a new server: every protocol under its group's
 * heading, in the server's group order and by title within one. Those
 * turned off in Settings are listed, disabled, with the reason.
 */
export class ProtocolMenu {
  constructor(
    private readonly catalog: Catalog,
    readonly value: string,
  ) {}

  groupTitle(p: Extension): string {
    return this.catalog.serverGroups.find((g) => g.id === p.server?.group)?.title ?? OTHER_GROUP
  }

  get items(): ProtocolItem[] {
    const groups = this.catalog.serverGroups
    const order = (e: Extension) => {
      const i = groups.findIndex((g) => g.id === e.server?.group)
      return i < 0 ? groups.length : i
    }
    const all = [...this.catalog.protocols].sort((a, b) => order(a) - order(b) || a.title.localeCompare(b.title))
    return all.flatMap((p): ProtocolItem[] => {
      const item: ProtocolItem = {
        value: p.name,
        title: p.title,
        line: p.summary,
        group: this.groupTitle(p),
        disabled: p.off,
        reason: p.off ? OFF_REASON : undefined,
        keywords: [p.name, ...p.specs.map((s) => s.id), p.usualPort],
        protocol: p,
      }
      return p.name === 'telnet' ? [item, ...this.ibmHosts(p)] : [item]
    })
  }

  /** The IBM hosts, after telnet, for the block modes that are on. */
  private ibmHosts(telnet: Extension): ProtocolItem[] {
    return IBM_HOSTS.flatMap((h) => {
      const mode = this.catalog.extension(KIND.blockMode, h.mode)
      if (mode === undefined) return []
      const off = telnet.off || mode.off
      return [
        {
          value: IBM_PREFIX + h.family,
          title: h.title,
          line: `Telnet for IBM ${h.family} terminals only: ${mode.summary}.`,
          group: this.groupTitle(telnet),
          disabled: off,
          reason: off ? OFF_REASON : undefined,
          keywords: [...h.keywords, ...mode.specs.map((s) => s.id), telnet.usualPort],
          protocol: telnet,
          ibm: h.family,
        },
      ]
    })
  }
}

/**
 * How a protocol's accounts sign in, in plain words: "Password (optional)
 * or SSH key", "MPE HELLO user.PIPELINE, password optional", "No
 * accounts".
 */
export function signInLine(p: Extension): string {
  if (!p.hasAccounts) return 'No accounts: anyone connects'
  const logon = p.accountForm?.logon ?? ''
  if (logon !== '') return `${logon}, password optional`
  const ways = p.auth.map((m) => (m === 'password' ? `${AUTH[m]} (optional)` : (AUTH[m] ?? m)))
  const first = ways.join(' or ')
  return `${first.charAt(0).toUpperCase()}${first.slice(1)}`
}

/** What it carries natively beyond the stream, in plain words; '' for the stream alone. */
export function nativeLine(p: Extension): string {
  const out = (p.info.native ?? []).map((d) => NATIVE[d] ?? d)
  if (out.length === 0) return ''
  const s = out.join(', ')
  return `${s.charAt(0).toUpperCase()}${s.slice(1)}`
}
