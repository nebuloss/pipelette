import { lazy, Suspense, useCallback, useEffect, useState } from 'react'
import { ApiError, api } from '../api/client'
import Settings from './features/settings'
import Traffic from './features/traffic'
import Overview from './features/overview'
import Servers from './features/servers'
import ServerPage from './features/servers/page'
import SignIn from './features/sign-in'
import ThemeToggle from './features/theme-toggle'
import { CatalogProvider, useCatalog } from './catalog'
import type { Catalog } from './domain/catalog'
import { Server } from './domain/server'
import { usePath, useUpdateAvailable } from './hooks'
import { factsOf, nameOf, useNames } from './names'
import { SessionProvider } from './session'
import {
  NEW,
  SECTION_LINKS,
  navLevel,
  pathOf,
  serverHref,
  serverPageOf,
  tabOf,
  trafficPageOf,
  trailOf,
  type NavLink,
  type Siblings,
  POPOUT,
  reloadOnNextNavigation,
} from './route'
import { AppTitle, Breadcrumbs, Button, ConfirmProvider, IconLink, NavRail, Spinner, VersionTag } from './primitives'

// The pop-out is a terminal and nothing else: xterm.js comes with it, not
// with the app (as the Sessions pages load it, servers/page.tsx).
const TerminalPopout = lazy(() => import('./features/servers/popout'))

type State = { phase: 'probing' } | { phase: 'out'; version: string } | { phase: 'in'; version: string }

/**
 * One measure for every screen, so the page does not change width as you
 * move along the rail (claudication's MEASURE).
 */
const MEASURE = 'max-w-[110rem]'

const REPO = 'https://github.com/nebuloss/pipelette'

/**
 * Top-level controller (claudication's app.tsx shell): probes for a session,
 * then shows the sign-in screen or the app — header, trail, rail and page.
 */
export default function App() {
  const [state, setState] = useState<State>({ phase: 'probing' })
  const path = usePath()
  useNames()
  // A deploy since this tab loaded is taken without asking at the first
  // moment it loses nothing (as claudication): at once when no form or
  // dialog is open, else on the next move to another page, or when the tab
  // is left with nothing open.
  const updated = useUpdateAvailable()
  useEffect(() => {
    if (!updated) return
    reloadOnNextNavigation()
    // Not while typing, in a dialog, or with a terminal connected.
    const safe = () => {
      const typing = document.activeElement?.matches('input, textarea, select, [contenteditable="true"]') === true
      return !typing && document.querySelector('[role="dialog"], [aria-modal="true"], .xterm') === null
    }
    if (safe()) {
      window.location.reload()
      return
    }
    const onHide = () => {
      if (document.visibilityState === 'hidden' && safe()) window.location.reload()
    }
    document.addEventListener('visibilitychange', onHide)
    return () => document.removeEventListener('visibilitychange', onHide)
  }, [updated])

  const probe = useCallback(async () => {
    try {
      const s = await api.session.current()
      setState(s.authenticated ? { phase: 'in', version: s.version } : { phase: 'out', version: s.version })
    } catch (err) {
      if (!(err instanceof ApiError) || !err.isUnauthenticated) console.warn('session probe failed:', err)
      // The sign-in screen is the one that can report it.
      setState({ phase: 'out', version: '' })
    }
  }, [])

  useEffect(() => {
    void probe()
  }, [probe])

  // A lapsed session, from anywhere signed in, re-probes: that lands on the
  // sign-in screen. Stable, so the provider installs it once.
  const expired = useCallback(() => void probe(), [probe])

  if (state.phase === 'probing') {
    return (
      <div className="grid min-h-dvh place-items-center text-on-surface-variant">
        <Spinner className="size-6" />
      </div>
    )
  }
  if (state.phase === 'out') {
    return <SignIn version={state.version} onSignedIn={() => void probe()} />
  }

  const signOut = async () => {
    try {
      await api.session.signOut()
    } catch {
      // Signing out locally matters more than the round trip succeeding.
    }
    void probe()
  }
  // A page alone in its own window: no chrome.
  if (path[0] === POPOUT) {
    return (
      <SessionProvider onExpired={expired}>
        <CatalogProvider>
          <Suspense fallback={<Spinner className="m-6 size-6" />}>
            <TerminalPopout id={path[2] ?? ''} />
          </Suspense>
        </CatalogProvider>
      </SessionProvider>
    )
  }
  return (
    <SessionProvider onExpired={expired}>
      <ConfirmProvider>
        {/* Above the chrome: the rail lists Settings' pages from it. */}
        <CatalogProvider>
          <Shell version={state.version} path={path} onSignOut={() => void signOut()} />
        </CatalogProvider>
      </ConfirmProvider>
    </SessionProvider>
  )
}

/** The signed-in app: header, trail, rail and page. */
function Shell({ version, path, onSignOut }: { version: string; path: string[]; onSignOut: () => void }) {
  const catalog = useCatalog()
  const here = pathOf(...path)
  const tab = tabOf(here)
  const [, item = '', page, account] = path
  const level = navLevel(here, factsOf, catalog.kindNames)
  const trail = trailOf(here, nameOf, catalog.kindNames)
  return (
        <div className="min-h-dvh">
          {/* z-30: the app's chrome, everything on a screen scrolls under it. */}
          <header className="sticky top-0 z-30 bg-surface/85 backdrop-blur-md">
            <div className={`mx-auto flex ${MEASURE} items-center justify-between gap-4 px-4 pt-4 sm:px-6`}>
              <AppTitle version={version !== '' ? <VersionTag>{version}</VersionTag> : undefined} />
              <div className="flex min-w-0 flex-wrap items-center justify-end gap-2 whitespace-nowrap">
                <IconLink label="Source on GitHub" href={REPO}>
                  <path d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12" />
                </IconLink>
                <ThemeToggle />
                <Button variant="text" icon="logout" onClick={onSignOut}>
                  Sign out
                </Button>
              </div>
            </div>
            <div className={`mx-auto ${MEASURE} px-4 pt-3 pb-3 sm:px-6`}>
              <Breadcrumbs trail={trail} siblingsOf={(s) => siblingsOf(s, catalog)} />
            </div>
          </header>

          <div className={`mx-auto w-full ${MEASURE} px-4 sm:px-6 md:flex md:items-start md:gap-8 md:pt-6`}>
            <aside className="hidden w-52 shrink-0 md:sticky md:top-32 md:block">
              <NavRail level={level} />
            </aside>
            <div className="pt-4 md:hidden">
              <NavRail level={level} row />
            </div>
            <main className={`min-w-0 flex-1 pt-6 ${tab === 'monitor' ? 'pb-6' : 'pb-16'} md:pt-0`}>
                {tab === 'overview' && <Overview />}
                {/* Keyed by the item, so moving from one server to another
                    starts clean rather than showing the last one's state;
                    moving between one server's pages keeps what it read. */}
                {tab === 'servers' &&
                  (item === '' || item === NEW ? (
                    <Servers key={item} adding={item === NEW} />
                  ) : (
                    <ServerPage
                      key={item}
                      id={item}
                      page={serverPageOf(page)}
                      account={serverPageOf(page) === 'accounts' && account !== undefined ? account : null}
                      session={serverPageOf(page) === 'sessions' && account !== undefined ? account : null}
                    />
                  ))}
                {tab === 'monitor' && <Traffic page={trafficPageOf(item)} />}
                {/* Keyed by the page, so a kind's page starts clean. */}
                {tab === 'settings' && <Settings key={item} page={item} />}
            </main>
          </div>
        </div>
  )
}

/** What a crumb's menu offers: the sections, or every server (by UID), on the page of theirs this one is on. */
async function siblingsOf(s: Siblings, catalog: Catalog): Promise<NavLink[]> {
  if (s.kind === 'sections') return SECTION_LINKS
  const list = await api.servers.list()
  return list.map((l) => ({ href: serverHref(l.uid, s.page), label: l.name, detail: `${catalog.protocolTitle(l.proto)} · ${new Server(l).where}` }))
}
