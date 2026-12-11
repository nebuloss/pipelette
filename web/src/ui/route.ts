/**
 * The admin UI's page tree, and reading a location against it.
 *
 *   /                    the overview
 *   /servers             the servers
 *   /servers/new         adding one
 *   /servers/<id>        one server: its state and its settings
 *   /accounts            the accounts
 *   /accounts/<id>       one account
 *   /extensions          what is built in
 *
 * Pure: string in, string out, no window, apart from navigate().
 */
import type { IconName } from './primitives/icons'

/** The top-level screens, in the order the rail lists them. */
export const TABS = [
  { id: 'overview', label: 'Overview' },
  { id: 'servers', label: 'Servers', icon: 'servers' },
  { id: 'accounts', label: 'Accounts', icon: 'accounts' },
  { id: 'extensions', label: 'Extensions', icon: 'extensions' },
] as const satisfies readonly { id: string; label: string; icon?: IconName }[]
export type Tab = (typeof TABS)[number]['id']

/** The sections whose items have a page of their own. */
export type ItemKind = 'servers' | 'accounts'

/** The path segment of the page that adds a server. */
export const NEW = 'new'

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

export const serverHref = (id: number | string) => pathOf('servers', id)
export const accountHref = (id: number | string) => pathOf('accounts', id)
export const NEW_SERVER_HREF = pathOf('servers', NEW)

/**
 * The page a path means, as its canonical path. Every unknown part falls back
 * to its section rather than to a blank screen: a URL is something people
 * type, edit and truncate.
 */
export function canonical(pathname: string): string {
  const [top, a] = segments(pathname)
  switch (top) {
    case 'servers':
    case 'accounts':
      if (a === undefined) return pathOf(top)
      if (top === 'servers' && a === NEW) return NEW_SERVER_HREF
      return /^\d+$/.test(a) ? pathOf(top, a) : pathOf(top)
    case 'extensions':
      return pathOf(top)
  }
  return '/'
}

/** The top-level screen a canonical path is on. */
export function tabOf(pathname: string): Tab {
  const top = segments(pathname)[0]
  return TABS.some((t) => t.id === top) ? (top as Tab) : 'overview'
}

/** The places beside a step of the trail, which its crumb offers. */
export type Siblings = { kind: 'sections' } | { kind: ItemKind }

/** A place to go: where, and what the navigation calls it. */
export type NavLink = {
  href: string
  label: string
  icon?: IconName
  siblings?: Siblings
  /** A second line that tells apart two places: a server's type and address. */
  detail?: string
}

/** The navigation for one page: the sections, which one this is, and the way up from an item. */
export type NavLevel = {
  back?: NavLink
  items: NavLink[]
  current: string
}

/** Names a server or an account by id, for the trail and the Back button. */
export type Namer = (kind: ItemKind, id: string) => string

const tabIcon = (t: (typeof TABS)[number]): IconName | undefined => ('icon' in t ? t.icon : undefined)

/** The sections, the overview being the trail's home step rather than an entry. */
export const SECTION_LINKS: NavLink[] = TABS.flatMap((t) =>
  t.id === 'overview' ? [] : [{ href: pathOf(t.id), label: t.label, icon: tabIcon(t) }],
)

/** The first step of every trail. */
export const ROOT_CRUMB: NavLink = { href: '/', label: 'Overview' }

/** The navigation level of a canonical path. */
export function navLevel(pathname: string): NavLevel {
  const [top, id] = segments(pathname)
  const tab = TABS.find((t) => t.id === tabOf(pathname))!
  const level: NavLevel = { items: SECTION_LINKS, current: tab.id === 'overview' ? '/' : pathOf(tab.id) }
  if ((top === 'servers' || top === 'accounts') && id !== undefined) {
    level.back = { href: pathOf(top), label: tab.label, icon: tabIcon(tab) }
  }
  return level
}

/** Every level from the root down to this page, each but the last a link. */
export function trailOf(pathname: string, name: Namer): NavLink[] {
  const [top, id] = segments(pathname)
  const out: NavLink[] = [ROOT_CRUMB]
  const tab = TABS.find((t) => t.id === tabOf(pathname))!
  if (tab.id === 'overview') return out
  out.push({ href: pathOf(tab.id), label: tab.label, icon: tabIcon(tab), siblings: { kind: 'sections' } })
  if ((top === 'servers' || top === 'accounts') && id !== undefined) {
    if (top === 'servers' && id === NEW) {
      out.push({ href: NEW_SERVER_HREF, label: 'New server' })
    } else {
      out.push({ href: pathOf(top, id), label: name(top, id), siblings: { kind: top } })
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
