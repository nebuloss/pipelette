import { OFF_REASON, type Catalog, type CatalogItem, type Extension } from './catalog'
import { OptionField } from './options'
import { TerminalMenu, type TerminalType } from './terminal-type'
import type { ServerDraft } from './server'

/**
 * A server's Terminal: what its clients are, one of
 *
 * - the client's terminal type, as the client announces it (with the type
 *   for clients that never say): term_force false;
 * - a fixed type, every session's: term with term_force (on a protocol
 *   whose clients never say their type, the one type there is);
 * - IBM 3270 or IBM 5250 displays, any model the client announces: telnet
 *   with its option `ibm` at "3270" or "5250", in its EBCDIC code page.
 *
 * As a picker value: CLIENT_TERMINAL, IBM_TERMINAL and the family, or the
 * fixed type's name.
 */
export const CLIENT_TERMINAL = 'client:'
export const IBM_TERMINAL = 'ibm:'

/** The telnet option saying which IBM block modes it serves. */
export const IBM_OPTION = 'ibm'
/** The telnet option naming the EBCDIC code page. */
export const CODE_PAGE_OPTION = 'code_page'

/** The heading of the IBM display choices in the Terminal picker. */
const IBM_GROUP = 'IBM block mode'

/** What each EBCDIC code page is for, as the code page choice says it. */
export const CODE_PAGES: Record<string, string> = {
  '037': 'US, Canada',
  '273': 'Germany, Austria',
  '277': 'Denmark, Norway',
  '278': 'Finland, Sweden',
  '280': 'Italy',
  '284': 'Spain, Latin America',
  '285': 'United Kingdom',
  '297': 'France',
  '500': 'International',
  '871': 'Iceland',
  '1047': 'Open systems (Latin-1)',
  '1140': 'US, Canada, with the euro',
  '1141': 'Germany, Austria, with the euro',
  '1142': 'Denmark, Norway, with the euro',
  '1143': 'Finland, Sweden, with the euro',
  '1144': 'Italy, with the euro',
  '1145': 'Spain, with the euro',
  '1146': 'United Kingdom, with the euro',
  '1147': 'France, with the euro',
  '1148': 'International, with the euro',
  '1149': 'Iceland, with the euro',
}

/** "IBM 3270 displays". */
export function ibmTitle(family: string): string {
  return `IBM ${family} displays`
}

/** One entry of the Terminal picker: the client's type, an IBM family, or a type. */
export interface ServerTerminalItem extends CatalogItem {
  kind: 'client' | 'ibm' | 'type'
  /** A fixed type's entry, when built in. */
  terminal?: TerminalType
  /** An IBM family's: "3270", its block mode and the models it takes. */
  ibm?: { family: string; mode: Extension; models: string[] }
}

/**
 * The Terminal choice of a server: the client's type first (where its
 * protocol reports one), the IBM families its protocol can serve alone
 * (telnet), then every character terminal type under its family's
 * heading, as TerminalMenu lists them.
 */
export class ServerTerminalMenu {
  constructor(
    private readonly catalog: Catalog,
    private readonly draft: ServerDraft,
  ) {}

  get protocol(): Extension | undefined {
    return this.draft.protocol(this.catalog)
  }

  /** Whether the protocol tells the server the client's type (telnet, SSH); unknown: assumed to. */
  get reports(): boolean {
    return this.protocol?.reportsTerm ?? true
  }

  /** The picker's value now. */
  get value(): string {
    return this.draft.terminalValue(this.catalog)
  }

  get kind(): ServerTerminalItem['kind'] {
    const v = this.value
    return v === CLIENT_TERMINAL ? 'client' : v.startsWith(IBM_TERMINAL) ? 'ibm' : 'type'
  }

  get items(): ServerTerminalItem[] {
    const out: ServerTerminalItem[] = []
    if (this.reports) {
      out.push({
        value: CLIENT_TERMINAL,
        title: "The client's terminal type",
        line: 'Each session gets the type its client announces',
        kind: 'client',
        keywords: ['client', 'announce', 'ttype', 'any'],
      })
    }
    const telnetOff = this.protocol?.off === true
    for (const { family, mode } of this.catalog.ibmFamilies(this.draft.proto)) {
      const off = telnetOff || mode.off
      out.push({
        value: IBM_TERMINAL + family,
        title: ibmTitle(family),
        line: `Any ${family} model the client announces, in block mode (${mode.name})`,
        group: IBM_GROUP,
        kind: 'ibm',
        disabled: off,
        reason: off ? OFF_REASON : undefined,
        keywords: [family, mode.name, 'ibm', 'ebcdic', 'block', ...mode.specs.map((s) => s.id)],
        ibm: { family, mode, models: this.models(family) },
      })
    }
    // A fixed type: the one set is listed even when it is not offered.
    const fixed = this.kind === 'type' ? this.draft.plain.term : ''
    for (const it of new TerminalMenu(this.catalog, fixed).items) {
      out.push({ ...it, kind: 'type' })
    }
    return out
  }

  /** The models of an IBM family the terminal types list: what the client may announce. */
  private models(family: string): string[] {
    const out: string[] = []
    for (const t of this.catalog.terminals) {
      const b = t.blockDisplay
      if (b?.family === family) out.push(b.term ?? t.name.toUpperCase())
    }
    return out.sort((a, b) => a.localeCompare(b, undefined, { numeric: true }))
  }

  /**
   * The Terminal as a summary says it: "The client's terminal type" and
   * "vt100 when it does not say"; "vt220" and "Fixed: every session";
   * "IBM 3270 displays" and "Code page 297: France".
   */
  get summary(): { title: string; line: string } {
    const d = this.draft
    switch (this.kind) {
      case 'client':
        return { title: "The client's terminal type", line: `${d.plain.term} for a client that does not say` }
      case 'ibm': {
        const cp = d.codePage
        return {
          title: ibmTitle(d.ibmFamily),
          line: `Any model the client announces; code page ${cp}${CODE_PAGES[cp] !== undefined ? ` (${CODE_PAGES[cp]})` : ''}`,
        }
      }
      default: {
        const t = new TerminalMenu(this.catalog, d.plain.term).chosen
        const how = this.reports
          ? 'fixed: every session, whatever the client says'
          : `${this.protocol?.title ?? d.proto} clients never say theirs`
        return { title: d.plain.term, line: `${t !== undefined ? `${t.summary}; ` : ''}${how}` }
      }
    }
  }
}

/**
 * A protocol option as the server's settings form draws it, where the
 * Terminal owns it: on IBM displays, `ibm` and `code_page` are the
 * Terminal's (not drawn again); otherwise `ibm` is folded away with only
 * what a character Terminal leaves (block mode by terminal type, or off)
 * and the code page, still the one an IBM client would get, folded away.
 */
export function shapeProtocolField(draft: ServerDraft, f: OptionField): OptionField | null {
  if (draft.proto !== 'telnet' || (f.name !== IBM_OPTION && f.name !== CODE_PAGE_OPTION)) return f
  if (draft.ibmFamily !== '') return null
  if (f.name === CODE_PAGE_OPTION) return new OptionField({ ...f.spec, advanced: true })
  const keep = (v: string) => v === 'auto' || v === 'off'
  return new OptionField({
    ...f.spec,
    advanced: true,
    choices: (f.spec.choices ?? []).filter(keep),
    choice_info: (f.spec.choice_info ?? []).filter((c) => keep(c.value)),
  })
}
