import type { ReactNode } from 'react'
import { useNow } from '../hooks'
import { toneContainer, type Tone } from '../styles/tone'
import { Button } from './button'
import { Tip } from './info'
import { Spinner } from './spinner'

/**
 * What a panel says about itself rather than about the data in it: that it is
 * loading, that it failed, that there is nothing, how old it is.
 */

/**
 * Every message in the UI that appears in response to something the operator
 * did goes through here, which is why the live region lives here too. Without
 * it a failure is a purely visual event: the text appears, nothing announces
 * it, and a screen-reader user is left looking at a form that seems to have
 * done nothing. `alert` is assertive, which is right for a failure and wrong
 * for anything else.
 */
export function Banner({
  children,
  tone = 'neutral',
  className = '',
}: {
  children: ReactNode
  tone?: Tone
  className?: string
}) {
  return (
    <div
      role={tone === 'error' ? 'alert' : 'status'}
      aria-live={tone === 'error' ? 'assertive' : 'polite'}
      className={`rounded-md3-m px-4 py-3 text-sm ${toneContainer[tone]} ${className}`}
    >
      {children}
    </div>
  )
}

/**
 * A failure from a load or a write, or nothing while there is none.
 *
 * Every panel wrote `{error !== '' && <Banner tone="error">…}` out by hand,
 * with its own margin each time; `className` is only ever a margin, for where
 * it sits in a card that does not space its children.
 */
export function ErrorBanner({ error, className = '' }: { error: string; className?: string }) {
  if (error === '') return null
  return (
    <Banner tone="error" className={className}>
      {error}
    </Banner>
  )
}

/**
 * A panel that could not load, with the way out of it.
 *
 * A bare error banner where a whole screen should be is a dead end: the tab
 * shows a red box and offers nothing to press, so the only recovery is knowing
 * to reload the page. A transient failure — a lapsed session, a server
 * restarting — should cost one click.
 */
export function ErrorState({
  message,
  onRetry,
  busy,
}: {
  message: string
  onRetry: () => void
  busy?: boolean
}) {
  return (
    <div className="flex flex-col items-start gap-4">
      <Banner tone="error">{message}</Banner>
      <Button variant="tonal" icon="refresh" onClick={onRetry} busy={busy === true}>
        {busy === true ? 'Retrying…' : 'Try again'}
      </Button>
    </div>
  )
}

/** A panel still waiting for its first answer. */
export function Loading({ children = 'Loading…' }: { children?: ReactNode }) {
  return (
    <p className="flex items-center gap-2 text-sm text-on-surface-variant">
      <Spinner /> {children}
    </p>
  )
}

/** A list or a report with nothing in it, said in its own words. */
export function Empty({ children }: { children: ReactNode }) {
  // A div, not a paragraph: a card caps its paragraphs at a reading width,
  // and this stands in for a table or a chart as wide as the card.
  return (
    <div className="w-full rounded-md3-m border border-dashed border-outline-variant px-4 py-10 text-center text-sm text-on-surface-variant">
      {children}
    </div>
  )
}

/**
 * Secondary text: a caption under a table, a line beside a button, what a
 * panel says instead of a chart. `xs` for a caption, `sm` for a sentence that
 * stands on its own.
 */
export function Muted({
  children,
  size = 'sm',
  as: Tag = 'p',
}: {
  children: ReactNode
  size?: 'xs' | 'sm'
  as?: 'p' | 'span'
}) {
  return (
    <Tag className={`${size === 'xs' ? 'text-xs' : 'text-sm'} text-on-surface-variant`}>
      {children}
    </Tag>
  )
}

/**
 * Error text from pipelette, shown exactly as it arrived ("listen tcp :22:
 * bind: permission denied"): never summarised, never anything but text.
 */
export function Verbatim({ children }: { children: string }) {
  return (
    <pre className="max-h-56 overflow-auto rounded-md3-m bg-surface-lowest p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap text-on-surface">
      {children}
    </pre>
  )
}

/**
 * What a panel that reads itself again says about that: how old its figures
 * are. A panel that updates silently and one that has quietly stopped look
 * identical; the dot and the age tell them apart.
 */
export function Freshness({
  updatedAt,
  refreshing,
  every,
}: {
  /** Epoch milliseconds of the last successful load; 0 before the first. */
  updatedAt: number
  refreshing: boolean
  /** How often it reads again, in milliseconds. */
  every: number
}) {
  const now = useNow()
  if (updatedAt === 0) return null

  const seconds = Math.max(0, Math.round((now - updatedAt) / 1000))
  // Late by more than two reads: pipelette is not answering.
  const stale = every > 0 && now - updatedAt > every * 2 + 2000
  const age =
    seconds < 5
      ? 'just now'
      : seconds < 60
        ? `${seconds}s ago`
        : seconds < 3600
          ? `${Math.floor(seconds / 60)}m ago`
          : `${Math.floor(seconds / 3600)}h ago`

  return (
    <Tip
      tip={
        stale
          ? `pipelette has not answered since ${age}: these figures may be out of date`
          : `Read again every ${Math.round(every / 1000)} s · last read ${age}`
      }
    >
      <span
        className="flex items-center gap-1.5 text-xs whitespace-nowrap text-on-surface-variant"
        aria-live="polite"
      >
        <span
          className={`size-1.5 shrink-0 rounded-full ${
            stale ? 'bg-error' : refreshing ? 'bg-primary' : 'bg-primary/50'
          }`}
          aria-hidden
        />
        {stale ? `offline · ${age}` : 'live'}
      </span>
    </Tip>
  )
}
