/**
 * The admin UI's page tree, and reading a location against it.
 *
 *   /                    the overview
 *   /servers             the servers
 *   /servers/new         adding one
 *   /servers/<uid>       one server's overview: its setup, each part edited
 *                        there in a dialog (#<part> opens one), and its state
 *   /servers/<uid>/<page>  its accounts, connections, sessions, logs
 *   /servers/<uid>/accounts/<account-uid>  one of its accounts
 *   /servers/<uid>/sessions/<session-id>   one of its live sessions (an admin
 *                                          terminal's UUID, or a session's number)
 *   /servers/<uid>/requests  its connections, open and past (the Connections page)
 *   /monitor             every server's connections: figures, per server
 *   /monitor/<page>      the connection log, the admin API's calls, the logs
 *   /settings            the extensions by kind, with how many are on
 *   /settings/<page>     one kind's extensions, each switched on or off;
 *                        API keys (/extensions lands on /settings)
 *
 * A server is a level of its own, as a client is in claudication: inside one,
 * the rail lists its pages instead of the sections. Monitor and Settings are
 * as claudication's Gateway and Settings: their own path is their overview,
 * and inside them the rail has a way back to the Overview and their pages.
 *
 * A server or an account is named in a path by its UID, which stays the same
 * for as long as it exists (DECISIONS.md, "Public ids are UUIDs"); its row
 * number, which URLs used before, is still read, and the page that loads it
 * moves the address to the UID.
 *
 * Pure: string in, string out, no window, apart from navigate() and
 * redirect().
 */
import type { IconName } from './primitives/icons'
import type { Tone } from './styles/tone'

/** The top-level screens, in the order the rail lists them. */
export const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'servers', label: 'Servers', icon: 'servers' },
  { id: 'monitor', label: 'Monitor', icon: 'traffic' },
  { id: 'settings', label: 'Settings', icon: 'settings' },
] as const satisfies readonly { id: string; label: string; icon?: IconName }[]
export type Tab = (typeof TABS)[number]['id']

/** The sections whose items have a page of their own. */
export type ItemKind = 'servers' | 'accounts' | 'terminals'

/** The path segment of the page that adds a server. */
export const NEW = 'new'

/** A page in a list of them: its path segment and how the nav names it. */
export type Section = { id: string; label: string; icon?: IconName }

/**
 * A server's pages under /servers/<id>, its overview being that path itself.
 * What it does now first, then who signs in, then trying it, then changing
 * it: the order an operator goes through a new server in. It is changed
 * from its overview, a dialog per part: there is no Settings page (an
 * old /servers/<uid>/settings#port lands on the overview, its hash
 * opening that dialog).
 */
export const SERVER_PAGES = [
  { id: 'accounts', label: 'Accounts', icon: 'accounts' },
  // What came to it, after who may: as claudication's Requests, among an
  // item's traffic pages; named Connections, as Monitor's log of the same
  // records is (the path keeps its first name, so links still land).
  { id: 'requests', label: 'Connections', icon: 'requests' },
  // Who is on it now, clients and admin terminals: watched, or opened.
  { id: 'sessions', label: 'Sessions', icon: 'terminal' },
  { id: 'logs', label: 'Logs', icon: 'logs' },
] as const satisfies readonly Section[]

/** A server's page, or '' for its overview: the only values its page dispatches on. */
export type ServerPageId = (typeof SERVER_PAGES)[number]['id'] | ''

/** A path segment as one of a server's pages, or '' (its overview) for anything else. */
export function serverPageOf(segment: string | undefined): ServerPageId {
  return SERVER_PAGES.find((p) => p.id === segment)?.id ?? ''
}

/**
 * Monitor's pages under /monitor, its overview (the figures, per server)
 * being that path itself, as claudication's Gateway: the connection log, then
 * the admin API's own calls.
 */
export const TRAFFIC_PAGES = [
  { id: 'connections', label: 'Connections', icon: 'requests' },
  { id: 'api', label: 'API calls', icon: 'api' },
  { id: 'logs', label: 'Logs', icon: 'logs' },
] as const satisfies readonly Section[]
export type TrafficPageId = (typeof TRAFFIC_PAGES)[number]['id'] | ''

export const trafficPageOf = (segment: string | undefined): TrafficPageId =>
  TRAFFIC_PAGES.find((p) => p.id === segment)?.id ?? ''

/** A Monitor page; `query` for a filtered log (?ip=127.0.0.1). */
export const trafficHref = (page: TrafficPageId = '', query = '') =>
  (page === '' ? pathOf('monitor') : pathOf('monitor', page)) + (query === '' ? '' : `?${query}`)

/**
 * The extension kinds Settings has a page for, in the order its rail lists
 * them: what a server is made of first (what it speaks, its emulation,
 * the shell and telnet details, what the screens draw). The kinds come from
 * the catalog; a kind not listed here still gets a page, after these, named
 * after itself, except those in NO_SWITCH.
 */
const SETTINGS_KINDS: { kind: string; id: string; label: string; icon: IconName }[] = [
  { kind: 'protocol', id: 'protocols', label: 'Protocols', icon: 'protocols' },
  // The UI's word for a backend is its emulation, everywhere.
  { kind: 'backend', id: 'backends', label: 'Applications', icon: 'backends' },
  { kind: 'shell command', id: 'shell-commands', label: 'Shell commands', icon: 'commands' },
  { kind: 'telnet option', id: 'telnet-options', label: 'Telnet options', icon: 'telnetOptions' },
  { kind: 'telnet block mode', id: 'block-modes', label: 'IBM block modes', icon: 'telnetOptions' },
  { kind: 'terminal', id: 'terminals', label: 'Terminal types', icon: 'terminals' },
  { kind: 'test screen', id: 'screens', label: 'Test screens', icon: 'screens' },
]

/**
 * Kinds with no Settings page: the transport (each server picks its own
 * when it is made, and turning plain TCP off would only stop nearly every
 * server) and the character sets (always on: a server's set is what its
 * clients are set to).
 */
export const NO_SWITCH: readonly string[] = ['transport', 'charset']

/** The API keys' page under Settings, after the kinds'. */
export const API_KEYS = 'api-keys'

/** A Settings page: one kind's (`kind` set), or the API keys'. */
export type SettingsPage = Section & { kind?: string }

/** A kind's page under Settings, as the rail and the trail name it. */
export function settingsPageOfKind(kind: string): SettingsPage {
  const k = SETTINGS_KINDS.find((x) => x.kind === kind)
  if (k !== undefined) return { id: k.id, label: k.label, icon: k.icon, kind }
  const id = `${kind.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-')}s`
  return { id, label: kind.charAt(0).toUpperCase() + kind.slice(1) + 's', icon: 'extensions', kind }
}

/** The kinds pipelette is known to have, for a rail drawn before the catalog is read. */
export const KNOWN_KINDS = SETTINGS_KINDS.map((k) => k.kind)

/** Settings' pages: the catalog's kinds, in the rail's order, then API keys. */
export function settingsPages(kinds: readonly string[] = KNOWN_KINDS): SettingsPage[] {
  const rank = (k: string) => {
    const i = SETTINGS_KINDS.findIndex((x) => x.kind === k)
    return i < 0 ? SETTINGS_KINDS.length : i
  }
  const sorted = kinds.filter((k) => !NO_SWITCH.includes(k)).sort((a, b) => rank(a) - rank(b))
  return [...sorted.map(settingsPageOfKind), { id: API_KEYS, label: 'API keys', icon: 'key' }]
}

/** A kind's Settings page; '' for Settings' overview. */
export const settingsHref = (kind = '') => (kind === '' ? pathOf('settings') : pathOf('settings', settingsPageOfKind(kind).id))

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

/** A server's or an account's UID, as the API gives it (a random UUID). */
const UID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/

/** Whether a path segment names a server or an account: its UID. */
export const isItemId = (s: string | undefined): s is string => s !== undefined && UID.test(s)

/** Whether a path segment names a live session: an admin terminal's UUID or a session's number. */
export const isSessionId = (s: string | undefined): s is string => s !== undefined && (UID.test(s) || /^\d+$/.test(s))

/** One account of a server: /servers/<uid>/accounts/<account-uid>. */
export const accountHref = (server: string, account: string) => pathOf('servers', server, 'accounts', account)

/** A server's overview, or one of its pages: /servers/<uid>[/<page>]. */
export const serverHref = (uid: string, page: ServerPageId = '') =>
  page === '' ? pathOf('servers', uid) : pathOf('servers', uid, page)
export const NEW_SERVER_HREF = pathOf('servers', NEW)

/**
 * A server's overview with one of its dialogs open: /servers/<uid>#bindings.
 * The parts are the Overview's (SERVER_DIALOGS in features/servers).
 */
export const serverDialogHref = (uid: string, part: string) => `${serverHref(uid)}#${encodeURIComponent(part)}`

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
      if (isItemId(a) && b === 'accounts' && isItemId(c)) return accountHref(a, c)
      if (isItemId(a) && b === 'sessions' && isSessionId(c)) return sessionHref(a, c)
      // A page it does not have lands on its overview.
      return isItemId(a) ? serverHref(a, serverPageOf(b)) : pathOf(top)
    case 'monitor':
      return trafficPageOf(a) === '' ? pathOf(top) : pathOf(top, a!)
    // A page per kind, which only the catalog knows: any page-like segment
    // is kept, and the page lands on the overview for one it has not got.
    case 'settings':
      return a !== undefined && /^[a-z0-9-]+$/.test(a) ? pathOf(top, a) : pathOf(top)
    case POPOUT:
      // /popout/terminal/<session-id>: a session alone, in its own window.
      return a === 'terminal' && isSessionId(b) ? pathOf(POPOUT, 'terminal', b) : '/'
  }
  return '/'
}

/** The top segment of pages shown alone, in a window of their own. */
export const POPOUT = 'popout'

/** A session in a window of its own, nothing else around it. */
export const sessionPopoutHref = (session: string) => pathOf(POPOUT, 'terminal', session)

/** One live session of a server: /servers/<uid>/sessions/<id>, an admin terminal's UUID or a session's number. */
export const sessionHref = (server: string, session: string) => pathOf('servers', server, 'sessions', session)

/** A path as a whole URL, to copy or open elsewhere. */
export const absoluteUrl = (href: string) => new URL(href, location.origin).href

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

/** Names a server or an account by the id in the path, for the trail and the Back button. */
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

/** The way up from Monitor and Settings: to the overview, drawn as home. */
const HOME: NavLink = { href: '/', label: 'Overview', icon: 'home' }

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
export function navLevel(pathname: string, describe?: Describer, kinds?: readonly string[]): NavLevel {
  const [top, id, page] = segments(pathname)
  // On their overview, no entry: the overview is the section itself.
  if (top === 'monitor') {
    return {
      back: HOME,
      items: TRAFFIC_PAGES.map((p) => ({ href: trafficHref(p.id), label: p.label, icon: p.icon })),
      current: trafficHref(trafficPageOf(id)),
    }
  }
  if (top === 'settings') {
    return {
      back: HOME,
      items: settingsPages(kinds).map((p) => ({ href: pathOf(top, p.id), label: p.label, icon: p.icon })),
      current: id === undefined ? pathOf(top) : pathOf(top, id),
    }
  }
  if (top === 'servers' && id !== undefined && id !== NEW) {
    const list = TABS.find((t) => t.id === top)!
    const back = { href: pathOf(top), label: list.label, icon: tabIcon(list) }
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
export function trailOf(pathname: string, name: Namer, kinds?: readonly string[]): NavLink[] {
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
      if (p === 'sessions' && account !== undefined) out.push({ href: sessionHref(id, account), label: name('terminals', account) })
    }
  }
  if (top === 'monitor' && id !== undefined) {
    const p = TRAFFIC_PAGES.find((x) => x.id === id)
    if (p !== undefined) out.push({ href: trafficHref(p.id), label: p.label })
  }
  if (top === 'settings' && id !== undefined) {
    const p = settingsPages(kinds).find((x) => x.id === id)
    if (p !== undefined) out.push({ href: pathOf(top, p.id), label: p.label })
  }
  return out
}

/**
 * Go somewhere without reloading the app. pushState is invisible to the
 * popstate listeners, so one is dispatched: "the location changed", in the
 * vocabulary every screen already listens in.
 */
let reloadOnNavigate = false

/** A newer UI is served: the next move to another page loads it for real. */
export function reloadOnNextNavigation() {
  reloadOnNavigate = true
}

export function navigate(url: string) {
  // A newer UI has been deployed since this one loaded: moving to another
  // page is the moment nothing is lost by loading it.
  if (reloadOnNavigate) {
    window.location.assign(url)
    return
  }
  window.history.pushState(null, '', url)
  window.dispatchEvent(new PopStateEvent('popstate'))
}
