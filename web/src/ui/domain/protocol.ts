import type { AuthMethod } from '../../api/client'
import { OFF_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'

/** One entry of the protocol choice; the protocol, built in. */
export interface ProtocolItem extends CatalogItem {
  protocol: Extension
}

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
    return all.map(
      (p): ProtocolItem => ({
        value: p.name,
        title: p.title,
        line: p.summary,
        group: this.groupTitle(p),
        disabled: p.off,
        reason: p.off ? OFF_REASON : undefined,
        // IBM 3270 and 5250 displays are a Terminal choice of telnet: found by those names too.
        keywords: [
          p.name,
          ...p.specs.map((s) => s.id),
          p.usualPort,
          ...this.catalog.ibmFamilies(p.name).flatMap((f) => [f.family, f.mode.name]),
        ],
        protocol: p,
      }),
    )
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
