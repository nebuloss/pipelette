/**
 * Instants and spans, as the screens print them (claudication's
 * ui/format/time.ts, the parts these screens use). Each takes the server's
 * ISO string and is total: one that does not parse comes back as a
 * fallback, never as "Invalid Date".
 */

function parse(iso: string | undefined): Date | null {
  if (iso === undefined || iso === '') return null
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? null : d
}

function isToday(d: Date): boolean {
  return d.toDateString() === new Date().toDateString()
}

/** The full local date and time, or `never` when there is no instant. */
export function dateTime(iso: string | undefined): string {
  if (iso === undefined || iso === '') return 'never'
  const d = parse(iso)
  return d === null ? iso : d.toLocaleString()
}

/** "2026-12-15 14:03:27", local time: a log's column, every row alike. */
export function fullStamp(iso: string): string {
  const d = parse(iso)
  if (d === null) return iso
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

/**
 * The time to the second, with the date in front only when it is not
 * today's: a log's column, read down the page. The full instant is the
 * cell's hover.
 */
export function sameDayStamp(iso: string): string {
  const d = parse(iso)
  if (d === null) return iso
  const time = d.toLocaleTimeString(undefined, { hour12: false })
  if (isToday(d)) return time
  return `${d.toLocaleDateString(undefined, { month: 'short', day: '2-digit' })} ${time}`
}

/** "3m ago", give or take, for something that happened; `never` for nothing. */
export function ago(iso: string | undefined, now = Date.now()): string {
  if (iso === undefined || iso === '') return 'never'
  const d = parse(iso)
  if (d === null) return ''
  const seconds = Math.max(0, (now - d.getTime()) / 1000)
  if (seconds < 10) return 'just now'
  if (seconds < 60) return `${Math.floor(seconds)}s ago`
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m ago`
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h ago`
  return `${Math.floor(seconds / 86400)}d ago`
}

/** A span in milliseconds as a clock reads it: "850ms", "12s", "3m 04s", "2h 10m". */
export function span(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  if (ms < 1000) return `${Math.round(ms)}ms`
  const s = Math.floor(ms / 1000)
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, '0')}s`
  const h = Math.floor(m / 60)
  if (h < 24) return `${h}h ${String(m % 60).padStart(2, '0')}m`
  return `${Math.floor(h / 24)}d ${h % 24}h`
}

/** The span between two instants; `until` absent is now, for what is still going on. */
export function between(from: string, until: string | undefined, now = Date.now()): string {
  const a = parse(from)
  if (a === null) return '—'
  const b = until === undefined || until === '' ? now : (parse(until)?.getTime() ?? NaN)
  return span(b - a.getTime())
}

/** A latency, in seconds once it is long enough to matter (claudication's millis). */
export function millis(ms: number): string {
  return ms < 1000 ? `${ms}ms` : `${(ms / 1000).toFixed(1)}s`
}
