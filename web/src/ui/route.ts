/**
 * The admin UI's page tree, and reading a location against it.
 *
 *   /                    the overview
 *   /servers             the servers
 *   /servers/new         adding one
 *   /servers/<id>        one server's overview: its state and connections
 *   /servers/<id>/<page> its accounts, its terminal, its settings
 *   /servers/<id>/accounts/<account>  one of its accounts
 *   /extensions          what is built in
 *
 * A server is a level of its own, as a client is in claudication: inside one,
 * the rail lists its pages instead of the sections.
 *
 * Pure: string in, string out, no window, apart from navigate().
 */
import type { IconName } from './primitives/icons'
import type { Tone } from './styles/tone'

/** The top-level screens, in the order the rail lists them. */
export const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'servers', label: 'Servers', icon: 'servers' },
  { id: 'extensions', label: 'Extensions', icon: 'extensions' },
] as const satisfies readonly { id: string; label: string; icon?: IconName }[]
export type Tab = (typeof TABS)[number]['id']

/** The sections whose items have a page of their own. */
export type ItemKind = 'servers' | 'accounts'

/** The path segment of the page that adds a server. */
export const NEW = 'new'

/** A page in a list of them: its path segment and how the nav names it. */
export type Section = { id: string; label: string; icon?: IconName }

/**
 * A server's pages under /servers/<id>, its overview being that path itself.
 * What it does now first, then who signs in, then trying it, then changing
 * it: the order an operator goes through a new server in.
 */
export const SERVER_PAGES = [
  { id: 'accounts', label: 'Accounts', icon: 'accounts' },
  { id: 'terminal', label: 'Terminal', icon: 'terminal' },
  { id: 'settings', label: 'Settings', icon: 'settings' },
] as const satisfies readonly Section[]

/** A server's page, or '' for its overview: the only values its page dispatches on. */
export type ServerPageId = (typeof SERVER_PAGES)[number]['id'] | ''

/** A path segment as one of a server's pages, or '' (its overview) for anything else. */
export function serverPageOf(segment: string | undefined): ServerPageId {
  return SERVER_PAGES.find((p) => p.id === segment)?.id ?? ''
}

/** The path's segments, decoded. A malformed escape is kept as it came. */
export function segments(pathname: string): string[] {
  return pathname
    .split('/')
    .filter((s) => s !== '')
    .map((s) => {
      try {
        return decodeURIComponent(s)
      } catch {
        return s
      }
    })
}

/** A path from segments, each encoded. */
export function pathOf(...parts: (string | number)[]): string {
  return '/' + parts.map((p) => encodeURIComponent(String(p))).join('/')
}

/** A server's overview, or one of its pages. */
/** One account of a server: /servers/<id>/accounts/<account>. */
export const accountHref = (server: number | string, account: number | string) =>
  pathOf('servers', server, 'accounts', account)

export const serverHref = (id: number | string, page: ServerPageId = '') =>
  page === '' ? pathOf('servers', id) : pathOf('servers', id, page)
export const NEW_SERVER_HREF = pathOf('servers', NEW)

/**
 * The page a path means, as its canonical path. Every unknown part falls back
 * to its section rather than to a blank screen: a URL is something people
 * type, edit and truncate.
 */
export function canonical(pathname: string): string {
  const [top, a, b, c] = segments(pathname)
  switch (top) {
    case 'servers':
      if (a === undefined) return pathOf(top)
      if (a === NEW) return NEW_SERVER_HREF
      if (/^\d+$/.test(a) && b === 'accounts' && c !== undefined && /^\d+$/.test(c)) return accountHref(a, c)
      // A page it does not have lands on its overview.
      return /^\d+$/.test(a) ? serverHref(a, serverPageOf(b)) : pathOf(top)
    case 'extensions':
      return pathOf(top)
    case POPOUT:
      // /popout/terminal/<id>: a server's terminal alone, in its own window.
      return a === 'terminal' && b !== undefined && /^\d+$/.test(b) ? pathOf(POPOUT, 'terminal', b) : '/'
  }
  return '/'
}

/** The top segment of pages shown alone, in a window of their own. */
export const POPOUT = 'popout'

/** A server's terminal in a window of its own; account: the one to sign in as. */
export function terminalPopoutHref(serverId: number, account?: number): string {
  const q = account !== undefined ? `?account=${account}` : ''
  return pathOf(POPOUT, 'terminal', serverId) + q
}

/** The top-level screen a canonical path is on. */
export function tabOf(pathname: string): Tab {
  const top = segments(pathname)[0]
  return TABS.some((t) => t.id === top) ? (top as Tab) : 'overview'
}

/** The places beside a step of the trail, which its crumb offers. */
export type Siblings = { kind: 'sections' } | { kind: ItemKind; page?: ServerPageId }

/** A place to go: where, and what the navigation calls it. */
export type NavLink = {
  href: string
  label: string
  icon?: IconName
  siblings?: Siblings
  /** A second line that tells apart two places: a server's type and address. */
  detail?: string
}

/**
 * The navigation for one page: the choices on its own level, which one this
 * is, and the way up. Inside a server, its pages, as claudication and
 * ozone do for an item.
 */
export type NavLevel = {
  /** The level above, named as itself, with its own glyph. */
  back?: NavLink
  items: NavLink[]
  current: string
}

/** Names a server by id, for the trail and the Back button. */
export type Namer = (kind: ItemKind, id: string) => string

/**
 * What the page that loaded a server told the navigation about it: the pages
 * it has not got (no Accounts for a type without them).
 */
export type ItemFacts = {
  status?: { label: string; tone: Tone }
  detail?: string
  without?: readonly ServerPageId[]
}
export type Describer = (kind: ItemKind, id: string) => ItemFacts | undefined

const tabIcon = (t: (typeof TABS)[number]): IconName | undefined => ('icon' in t ? t.icon : undefined)

/** The sections, the overview being the trail's home step rather than an entry. */
export const SECTION_LINKS: NavLink[] = TABS.flatMap((t) =>
  t.id === 'overview' ? [] : [{ href: pathOf(t.id), label: t.label, icon: tabIcon(t) }],
)

/** The first step of every trail. */
export const ROOT_CRUMB: NavLink = { href: '/', label: 'Overview' }

/**
 * The navigation level of a canonical path: at the top the sections; inside
 * a server the way back to the list and the server's pages. As in
 * claudication and ozone, the server's overview is no entry: it is the
 * server itself, reached by its crumb in the trail. A new server's page has
 * only the way back.
 */
export function navLevel(pathname: string, describe?: Describer): NavLevel {
  const [top, id, page] = segments(pathname)
  if (top === 'servers' && id !== undefined) {
    const list = TABS.find((t) => t.id === top)!
    const back = { href: pathOf(top), label: list.label, icon: tabIcon(list) }
    if (id === NEW) return { back, items: [], current: NEW_SERVER_HREF }
    const without = describe?.(top, id)?.without ?? []
    return {
      back,
      items: SERVER_PAGES.filter((p) => !without.includes(p.id)).map((p) => ({
        href: serverHref(id, p.id),
        label: p.label,
        icon: p.icon,
      })),
      current: serverHref(id, serverPageOf(page)),
    }
  }
  return { items: SECTION_LINKS, current: canonical(top === undefined ? '/' : pathOf(top)) }
}

/** Every level from the root down to this page, each but the last a link. */
export function trailOf(pathname: string, name: Namer): NavLink[] {
  const [top, id, page, account] = segments(pathname)
  const out: NavLink[] = [ROOT_CRUMB]
  const tab = TABS.find((t) => t.id === tabOf(pathname))!
  if (tab.id === 'overview') return out
  out.push({ href: pathOf(tab.id), label: tab.label, icon: tabIcon(tab), siblings: { kind: 'sections' } })
  if (top === 'servers' && id !== undefined) {
    if (id === NEW) {
      out.push({ href: NEW_SERVER_HREF, label: 'New server' })
    } else {
      // The server's step is its overview; a page of it is one step more.
      const p = serverPageOf(page)
      out.push({ href: serverHref(id), label: name(top, id), siblings: { kind: top, page: p } })
      const section = SERVER_PAGES.find((s) => s.id === p)
      if (section !== undefined) out.push({ href: serverHref(id, p), label: section.label })
      if (p === 'accounts' && account !== undefined) out.push({ href: accountHref(id, account), label: name('accounts', account) })
    }
  }
  return out
}

/**
 * Go somewhere without reloading the app. pushState is invisible to the
 * popstate listeners, so one is dispatched: "the location changed", in the
 * vocabulary every screen already listens in.
 */
export function navigate(url: string) {
  window.history.pushState(null, '', url)
  window.dispatchEvent(new PopStateEvent('popstate'))
}
