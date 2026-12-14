import type { ProcessHealth } from '../../api/types'
import { bytes, compact } from '../format/number'
import { Card, Chip, HoverTip, Muted } from '../primitives'

type Tone = 'ok' | 'warn' | 'error' | 'neutral'

/** 75% is worth a look, 90% is trouble: as claudication's overview. */
const toneOf = (pct: number | undefined): Tone => (pct === undefined ? 'neutral' : pct >= 90 ? 'error' : pct >= 75 ? 'warn' : 'ok')

const STROKE: Record<Tone, string> = {
  ok: 'stroke-primary',
  warn: 'stroke-warning',
  error: 'stroke-error',
  neutral: 'stroke-outline',
}

/** A ring filled to pct, its figure in the middle. */
function Gauge({ pct, tone, value, under }: { pct: number | undefined; tone: Tone; value: string; under: string }) {
  const r = 52
  const c = 2 * Math.PI * r
  const filled = pct === undefined ? 0 : Math.min(100, pct) / 100
  return (
    <div className="relative size-36 shrink-0">
      <svg viewBox="0 0 120 120" className="size-full -rotate-90" aria-hidden>
        <circle cx="60" cy="60" r={r} className="fill-none stroke-outline-variant/50" strokeWidth="10" />
        <circle
          cx="60"
          cy="60"
          r={r}
          className={`fill-none ${STROKE[tone]} transition-[stroke-dasharray] duration-500`}
          strokeWidth="10"
          strokeLinecap="round"
          strokeDasharray={`${filled * c} ${c}`}
        />
      </svg>
      <div className="absolute inset-0 grid place-content-center text-center">
        <span className="text-lg font-medium text-on-surface tabular-nums">{value}</span>
        <span className="text-xs text-on-surface-variant">{under}</span>
      </div>
    </div>
  )
}

/** One part of a bar of parts. */
type Part = { label: string; value: number; className: string; tip: string }

function PartsBar({ parts, total }: { parts: Part[]; total: number }) {
  return (
    <div className="flex flex-col gap-2">
      <div className="flex h-3 w-full overflow-hidden rounded-full bg-outline-variant/40">
        {parts.map((p) =>
          p.value > 0 ? (
            <div key={p.label} className={p.className} style={{ width: `${(p.value / total) * 100}%` }} title={`${p.label}: ${bytes(p.value)}`} />
          ) : null,
        )}
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-on-surface-variant">
        {parts.map((p) => (
          <HoverTip key={p.label} tip={p.tip} label={p.label}>
            <span className="inline-flex items-center gap-1.5">
              <span className={`size-2 rounded-full ${p.className}`} />
              {p.label} <span className="text-on-surface tabular-nums">{bytes(p.value)}</span>
            </span>
          </HoverTip>
        ))}
      </div>
    </div>
  )
}

/**
 * The process's health, as claudication's: memory resident against the
 * limit it runs under (a ring, warn at 75%, error at 90%), what that memory
 * is (Go heap in use, held idle, the runtime's and the binary's), then
 * goroutines, collections, and the room left where the database lives.
 */
export function HealthCard({ p }: { p: ProcessHealth }) {
  const pct = p.limit_bytes > 0 && p.rss_bytes > 0 ? (p.rss_bytes / p.limit_bytes) * 100 : undefined
  const tone = toneOf(pct)
  const diskUsed = p.disk_total_bytes - p.disk_free_bytes
  const diskPct = p.disk_total_bytes > 0 ? (diskUsed / p.disk_total_bytes) * 100 : undefined
  const runtimePart = Math.max(0, p.rss_bytes - p.heap_in_use_bytes - p.heap_idle_bytes)
  return (
    <Card
      title="Health"
      aside={pct !== undefined ? <Chip tone={tone}>{`${Math.round(pct)}% of its memory`}</Chip> : undefined}
      info={
        <p>
          The pipelette process: memory resident against the limit it runs under (GOMEMLIMIT, else its container's
          cgroup), the Go heap, and the room left on the disk holding its state.
        </p>
      }
    >
      <div className="flex flex-wrap items-center gap-6">
        <Gauge
          pct={pct}
          tone={tone}
          value={p.rss_bytes > 0 ? bytes(p.rss_bytes) : '—'}
          under={p.limit_bytes > 0 ? `of ${bytes(p.limit_bytes)}` : 'resident'}
        />
        <div className="flex min-w-0 flex-1 basis-72 flex-col gap-4">
          {p.rss_bytes > 0 && (
            <PartsBar
              total={Math.max(p.rss_bytes, p.heap_in_use_bytes + p.heap_idle_bytes)}
              parts={[
                { label: 'heap', value: p.heap_in_use_bytes, className: 'bg-primary', tip: 'The Go heap in use: sessions, buffers, file trees.' },
                { label: 'idle', value: p.heap_idle_bytes, className: 'bg-primary/40', tip: 'Heap held for reuse, not yet given back.' },
                { label: 'runtime', value: runtimePart, className: 'bg-outline', tip: 'Stacks, the runtime, the binary and the rest.' },
              ]}
            />
          )}
          <div className="flex flex-wrap gap-x-5 gap-y-1 text-sm text-on-surface-variant tabular-nums">
            <span>
              limit{' '}
              <span className="text-on-surface">
                {p.limit_bytes > 0 ? `${bytes(p.limit_bytes)} (${p.limit_from})` : 'none known'}
              </span>
            </span>
            <span>
              <span className="text-on-surface">{compact(p.goroutines)}</span> goroutines
            </span>
            <span>
              <span className="text-on-surface">{compact(p.gc_cycles)}</span> collections
            </span>
            <span>
              <span className="text-on-surface">{p.cpus}</span> CPU{p.cpus === 1 ? '' : 's'}
            </span>
            <span className="font-mono text-xs">{p.go_version}</span>
          </div>
          {p.disk_total_bytes > 0 && (
            <div className="flex flex-col gap-1">
              <div className="flex h-2 w-full overflow-hidden rounded-full bg-outline-variant/40">
                <div
                  className={toneOf(diskPct) === 'error' ? 'bg-error' : toneOf(diskPct) === 'warn' ? 'bg-warning' : 'bg-primary/70'}
                  style={{ width: `${diskPct}%` }}
                />
              </div>
              <Muted size="xs">
                Disk of the state directory: {bytes(p.disk_free_bytes)} free of {bytes(p.disk_total_bytes)}
              </Muted>
            </div>
          )}
        </div>
      </div>
    </Card>
  )
}
