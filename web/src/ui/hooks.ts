import { useCallback, useEffect, useRef, useState } from 'react'
import { messageOf } from '../api/client'
import { canonical, segments } from './route'
import { Runs } from './runs'
import { useSession } from './session'

/**
 * Where we are: the path's segments, after canonical() has completed it to a
 * page, and the address bar corrected to say so (replaceState: the short
 * form is the same page, not a step of history to walk back through).
 *
 * Still no router dependency. A read off location, one listener and one
 * pushState is the whole requirement.
 */
export function usePath(): string[] {
  const read = useCallback(() => {
    const { pathname, search, hash } = window.location
    const want = canonical(pathname)
    if (want !== pathname) window.history.replaceState(null, '', want + search + hash)
    return want
  }, [])
  const [path, setPath] = useState(read)
  useEffect(() => {
    const onPop = () => setPath(read())
    window.addEventListener('popstate', onPop)
    return () => window.removeEventListener('popstate', onPop)
  }, [read])
  return segments(path)
}

/** Close on Escape. */
export function useEscapeKey(handler: () => void, enabled = true) {
  useEffect(() => {
    if (!enabled) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') handler()
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [handler, enabled])
}

/**
 * Call `tick` every `everyMs` while the tab is visible, and once as soon as
 * it is shown again. Only one tick runs at a time; `tick` is read through a
 * ref, so a caller passes a fresh closure each render without restarting the
 * timer. 0 never ticks.
 */
export function usePoll(everyMs: number, tick: () => Promise<unknown> | void) {
  const tickRef = useRef(tick)
  tickRef.current = tick
  const busy = useRef(false)

  useEffect(() => {
    if (everyMs <= 0) return
    const fire = async () => {
      if (busy.current || document.visibilityState !== 'visible') return
      busy.current = true
      try {
        await tickRef.current()
      } finally {
        busy.current = false
      }
    }
    const timer = window.setInterval(() => void fire(), everyMs)
    const onVisible = () => void fire()
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [everyMs])
}

/**
 * Load something, with the three states every panel needs.
 *
 * `load` is held in a ref so `reload` stays stable across renders — a panel can
 * hand it to a child as an onChanged callback without re-running the effect on
 * every render. `deps` is what actually re-fetches: pass the window size, the
 * filter, whatever the request is a function of.
 *
 * `loading` is only ever true for the first fetch. A reload leaves the
 * previous data on screen rather than replacing a populated panel with a
 * spinner for a few hundred milliseconds.
 *
 * `every` reads again every so many milliseconds (usePoll), so states and
 * connection counts stay current. Three things keep that from being a
 * nuisance:
 *
 *   - A hidden tab does not read, and reads again once when it is shown.
 *   - Only one request is ever in flight. A poll while one is reading is
 *     skipped; a change of `deps` or a reload is a new question, so it
 *     aborts whatever is in flight and asks it (runs.ts).
 *   - A background failure does not replace the panel with an error. It keeps
 *     the last good figures on screen and lets the next poll recover,
 *     because one dropped read is not worth losing what you were reading.
 */
export function useLoader<T>(
  load: (signal: AbortSignal) => Promise<T>,
  { deps = [], every = 0 }: { deps?: unknown[]; every?: number } = {},
) {
  const loadRef = useRef(load)
  loadRef.current = load
  const session = useSession()
  const [runs] = useState(() => new Runs())

  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [updatedAt, setUpdatedAt] = useState(0)

  const run = useCallback(async (background: boolean) => {
    const ticket = runs.begin(background ? 'background' : 'replace')
    if (ticket === null) return
    // Cleared first, so a retry does not render the last failure while it is
    // in flight. Anything that reloads is saying "try again", and showing the
    // previous error until the new answer lands reads as the retry having
    // failed instantly. A background poll leaves it alone: it is not the user
    // asking, and clearing would flicker an error off and back on.
    if (background) setRefreshing(true)
    else setError('')
    try {
      const value = await loadRef.current(ticket.signal)
      // A newer run has the turn, so this answer is to a question nobody is
      // asking any more.
      if (!runs.owns(ticket)) return
      setData(value)
      setError('')
      setUpdatedAt(Date.now())
    } catch (err) {
      if (!runs.owns(ticket)) return
      // A 401 means the session lapsed while the tab was open. Only the shell
      // can show a sign-in screen, so it decides what happens next.
      if (session.report(err)) return
      if (!background) setError(messageOf(err))
    } finally {
      // Only the run that still holds the turn settles the panel: one that was
      // pre-empted must not take the spinner off its successor.
      if (runs.end(ticket)) {
        setLoading(false)
        setRefreshing(false)
      }
    }
  }, [runs, session])

  const reload = useCallback(() => run(false), [run])

  useEffect(() => {
    void run(false)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps)

  useEffect(() => () => runs.cancel(), [runs])

  usePoll(every, () => run(true))

  // Put an answer in place without asking again: a write that answers the
  // new state (a switch's catalog).
  const replace = useCallback((value: T) => {
    runs.cancel()
    setData(value)
    setError('')
    setLoading(false)
    setRefreshing(false)
    setUpdatedAt(Date.now())
  }, [runs])

  return { data, error, loading, reload, setError, refreshing, updatedAt, setData: replace }
}

/**
 * A write, with the two states every button that makes one needs: which one
 * is in flight, and what went wrong.
 *
 * `run(key, fn)` always clears the busy state, however `fn` ends; reports a
 * failure through messageOf; and hands a lapsed session to the shell. It says
 * whether `fn` succeeded, for the callers that undo an optimistic change.
 *
 * `key` names which of a panel's actions is running, so one row can show a
 * spinner while the others are merely disabled; a panel with one action
 * passes any name and reads `pending`.
 *
 */
export function useAction<K extends string = string>() {
  const session = useSession()
  const [busy, setBusy] = useState<K | ''>('')
  const [error, setError] = useState('')

  const run = useCallback(
    async (key: K, fn: () => Promise<unknown>): Promise<boolean> => {
      setBusy(key)
      setError('')
      try {
        await fn()
        return true
      } catch (err) {
        if (session.report(err)) return false
        setError(messageOf(err))
        return false
      } finally {
        setBusy('')
      }
    },
    [session],
  )

  return { busy, pending: busy !== '', error, setError, run }
}

/**
 * A clock that ticks only as often as something needs re-rendering.
 *
 * "Updated 12s ago" is a lie the moment it is painted unless something
 * re-renders it, but it is not worth a render a second either. One a second
 * for the first minute is what the labels need; past that they are counting
 * minutes and nobody is watching that closely.
 */
export function useNow(everyMs = 1000): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') setNow(Date.now())
    }, everyMs)
    return () => window.clearInterval(timer)
  }, [everyMs])
  return now
}

/** The entry script a copy of index.html loads, or '' when there is none. */
function entryScript(html: string): string {
  return /<script[^>]*type="module"[^>]*src="([^"]+)"/.exec(html)?.[1] ?? ''
}

/**
 * Whether pipelette now serves a newer UI than the one this tab runs (as
 * claudication's): polling re-reads data, never the code, so a tab opened
 * before a deploy kept the old bundle until a forced reload.
 *
 * Compares the entry script this page loaded with the one index.html names
 * now: asset names carry a content hash, so it changes exactly when the UI
 * does. Checked every minute while the tab is visible, and when it becomes
 * visible again.
 */
export function useUpdateAvailable(): boolean {
  const [stale, setStale] = useState(false)
  useEffect(() => {
    const running = document.querySelector<HTMLScriptElement>('script[type="module"][src]')?.getAttribute('src') ?? ''
    if (running === '' || stale) return
    const check = async () => {
      if (document.visibilityState !== 'visible') return
      try {
        const res = await fetch('/', { cache: 'no-cache', credentials: 'same-origin' })
        if (!res.ok) return
        const served = entryScript(await res.text())
        if (served !== '' && served !== running) setStale(true)
      } catch {
        // Offline, or pipelette restarting: the next check tells.
      }
    }
    const timer = window.setInterval(() => void check(), 60_000)
    document.addEventListener('visibilitychange', check)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', check)
    }
  }, [stale])
  return stale
}
