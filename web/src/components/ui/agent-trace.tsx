"use client"

// Started from the "Agent Trace" component by n1m4mz on 21st.dev
// (https://21st.dev/@n1m4mz/components/agent-trace), since changed substantially.
// See THIRD_PARTY_NOTICES.md.

import * as React from "react"
import { Bot, ChevronRight, CircleAlert, Cpu, FileText, Pause, Play, Wrench, Zap } from "lucide-react"
import { actorKey, actorLabel, actorStyle } from "@/lib/actor"
import { latestStep, StepList, StepMarks, stepText, type TraceStep } from "@/components/ui/agent-steps"
import { formatIdle, timeScale, type TimeBreak, type TimeScale } from "@/lib/timescale"
import { cn } from "@/lib/utils"

/** What produced the span. Drives the icon and whether the bar uses the accent color. */
export type SpanKind = "agent" | "model" | "tool" | "io"

/** How the span finished. `cached` means it returned without doing the work. */
export type SpanStatus = "ok" | "error" | "cached"

export interface TraceSpan {
  /** Stable id. Used for React keys and for `parentId` links. */
  id: string
  /** Tool, model or sub-agent name, e.g. `search_docs`. Rendered in the name gutter. */
  label: string
  /** Start offset in milliseconds from the beginning of the run. */
  start: number
  /** End offset in milliseconds. For a span still in flight, pass the current time. */
  end: number
  /** Defaults to `"tool"`. `agent` and `model` spans are drawn in the theme's primary color. */
  kind?: SpanKind
  /** Defaults to `"ok"`. `error` draws the bar in the destructive color. */
  status?: SpanStatus
  /** Id of the span this one runs inside. Children are indented under their parent. */
  parentId?: string
  /** One-line result shown on the right once the span finishes, e.g. `"12 matches"`. */
  detail?: string
  /** Tokens billed to this span. Counts up as the span replays; shown instead of `detail`. */
  tokens?: number
  /** Attempt number. Anything above 1 renders a `×n` retry chip next to the label. */
  attempt?: number
  /** Short tag that tells apart siblings whose labels look alike, e.g. a task id suffix. Never truncated. */
  hint?: string
  /** Who did the work. Shown as a colored pill first in the row; the bar takes the same color. */
  actor?: string
  /** The actor's color (CSS). The caller assigns it per trace so actors never share one. */
  color?: string
  /** Readable title shown instead of `label` (in the sans font). */
  title?: string
  /** Small muted tag after the title, e.g. the work kind (plan, slice, qa). */
  tag?: string
  /** Still running for real (not just in the replay): the bar gets moving stripes. */
  live?: boolean
  /** A unit of assigned work. The parallelism summary and sparkline count these. */
  task?: boolean
  /** Short worker chip after the actor pill, e.g. `W2`. */
  worker?: string
  /** The agent's own steps inside this span: drawn as marks in the bar, latest one named on the right,
   *  listed when the row is expanded. */
  steps?: TraceStep[]
}

export type TraceRunStatus = "running" | "failed" | "completed"

export interface AgentTraceProps extends React.ComponentProps<"div"> {
  /** The run. Order is derived from `start` and `parentId`, so the array can be in any order. */
  spans: TraceSpan[]
  /** Total run length in milliseconds. Defaults to the largest `end` in `spans`. */
  duration?: number
  /** Long stretches with nothing running. Each is drawn as one narrow, labelled break. */
  breaks?: TimeBreak[]
  /** Total time nothing ran, for the header's working / idle split. */
  idleMs?: number
  /** Small tags after the title, e.g. the feature. */
  tags?: string[]
  /** Run identifier shown in the header, e.g. `run_7c41f2`. Small and muted when `title` is set. */
  runId?: string
  /** Main header title, e.g. the feature or root span name. */
  title?: string
  /** The run's real outcome for the header badge. Without it, the badge follows the playhead. */
  status?: TraceRunStatus
  /** Controlled selection: the highlighted span id. */
  selectedId?: string | null
  /** Dim every row whose actor is not this one (compared case-insensitively). */
  focusActor?: string | null
  /** Model or agent name shown next to the run id. */
  model?: string
  /** Playhead position in milliseconds. Changing it seeks. Reduced motion pins it to the end of the run. */
  defaultTime?: number
  /** Start replaying on mount. Ignored under `prefers-reduced-motion`. */
  autoPlay?: boolean
  /** Restart after the run finishes. Off by default: a finished run is the best-looking resting state. */
  loop?: boolean
  /** Playback rate. 1 replays the run in real time. */
  speed?: number
  /** Pause at the end of the run before looping, in milliseconds. */
  holdMs?: number
  /** Show the time ruler and its gridlines. */
  showRuler?: boolean
  /** Show the play button, the scrub rail and the clock. */
  showTransport?: boolean
  /** Show token counts for spans that carry them. */
  showTokens?: boolean
  /** Width of the name gutter in pixels, used once the card itself is at least 448px wide. Without
   *  it the gutter is 40% of the card. Either way the user can drag the gutter edge to resize it. */
  labelWidth?: number
  /** Height of one span row in pixels. */
  rowHeight?: number
  /** Called when a row is activated. Selecting never moves the playhead. */
  onSpanSelect?: (span: TraceSpan) => void
}

interface LaidSpan extends TraceSpan {
  depth: number
  dur: number
}

interface RowHandle {
  el: HTMLElement
  meta: HTMLElement | null
  dur: HTMLElement | null
  status: HTMLElement | null
  span: LaidSpan
  lastP: number
  lastState: string
  lastMeta: string
  lastDur: string
}

const KIND_ICON = { agent: Bot, model: Cpu, tool: Wrench, io: FileText } as const
const S = 1000
const M = 60 * S
const H = 60 * M
const NICE_TICKS = [50, 100, 250, 500, S, 2 * S, 5 * S, 10 * S, 15 * S, 30 * S, M, 2 * M, 5 * M, 10 * M, 15 * M, 30 * M, H, 2 * H, 3 * H, 6 * H, 12 * H, 24 * H]

/** A round step that puts at most 8 ticks on the axis. */
export const niceStep = (total: number) => NICE_TICKS.find((t) => total / t <= 8) ?? Math.ceil(total / 8 / (24 * H)) * 24 * H

/** Human duration with whole units past a minute: 250ms, 30s, 1m 30s, 12m, 1h 5m. */
export const formatSpan = (ms: number) => {
  if (ms < S) return `${Math.round(ms)}ms`
  const total = Math.round(ms / S)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (h > 0) return m > 0 ? `${h}h ${m}m` : `${h}h`
  if (m > 0) return s > 0 ? `${m}m ${s}s` : `${m}m`
  return `${s}s`
}

/** The transport clock: fixed width per run so the digits do not jitter. */
const formatClock = (ms: number, total: number) => {
  if (total < M) return `${(ms / S).toFixed(2)}s`
  const s = Math.floor(ms / S)
  const hh = Math.floor(s / 3600)
  const mm = String(Math.floor((s % 3600) / 60)).padStart(hh > 0 ? 2 : 1, "0")
  const ss = String(s % 60).padStart(2, "0")
  return hh > 0 ? `${hh}:${mm}:${ss}` : `${mm}:${ss}`
}

const STATUS_BADGE: Record<TraceRunStatus, { text: string; className: string }> = {
  running: { text: "Running", className: "border-primary/40 text-primary" },
  failed: { text: "Failed", className: "border-destructive/40 text-destructive" },
  completed: { text: "Completed", className: "border-border text-muted-foreground" },
}

/** Drawn width of an idle break: room for its sideways label. */
const BREAK_PX = 20

const clamp = (v: number, lo: number, hi: number) => (v < lo ? lo : v > hi ? hi : v)

/** Deterministic thousands separator — `toLocaleString` differs between server and client. */
const groupDigits = (n: number) => String(n).replace(/\B(?=(\d{3})+(?!\d))/g, ",")

const formatMs = (ms: number) =>
  ms < 1000 ? `${Math.round(ms)}ms` : ms < 60_000 ? `${(ms / 1000).toFixed(ms < 10_000 ? 2 : 1)}s` : formatSpan(ms)

/**
 * What the result column says. Tokens win when a span has them and `showTokens` is on, because they
 * are the number that makes a run legible as an agent run; `detail` is both the fallback for spans
 * without tokens and what the whole column shows when `showTokens` is off. Either way a result only
 * appears once the playhead has finished the span — you do not know the answer before it returns.
 */
const metaText = (span: LaidSpan, progress: number, showTokens: boolean) =>
  span.tokens != null && showTokens
    ? `${groupDigits(Math.round(span.tokens * progress))} tk`
    : progress >= 1
      ? (span.detail ?? "")
      : ""

const STATUS_WORD = { queued: "queued", running: "running", done: "succeeded", error: "failed" } as const

/** The row's status in words, for the screen-reader-only line. Shared so the first render and the
 *  playhead loop can never disagree. */
const statusWord = (span: LaidSpan, state: keyof typeof STATUS_WORD) =>
  state === "done" && span.status === "cached" ? "served from cache" : STATUS_WORD[state]

/** Layout runs in the browser only, where useLayoutEffect avoids a frame of the finished run. */
const useIsomorphicLayoutEffect = typeof window === "undefined" ? React.useEffect : React.useLayoutEffect

/** Flatten spans into rows: children under their parent, siblings by start time; cycles and orphans tolerated. */
function layout(spans: TraceSpan[]): LaidSpan[] {
  const children = new Map<string, TraceSpan[]>()
  const ids = new Set(spans.map((s) => s.id))
  for (const s of spans) {
    const key = s.parentId && s.parentId !== s.id && ids.has(s.parentId) ? s.parentId : ""
    const list = children.get(key)
    if (list) list.push(s)
    else children.set(key, [s])
  }
  const out: LaidSpan[] = []
  const seen = new Set<string>()
  const walk = (parent: string, depth: number) => {
    for (const kid of (children.get(parent) ?? []).slice().sort((a, b) => a.start - b.start)) {
      if (seen.has(kid.id)) continue
      seen.add(kid.id)
      out.push({ ...kid, depth, dur: Math.max(0, kid.end - kid.start) })
      walk(kid.id, depth + 1)
    }
  }
  walk("", 0)
  for (const s of spans) if (!seen.has(s.id)) out.push({ ...s, depth: 0, dur: Math.max(0, s.end - s.start) })
  return out
}

interface TraceSpanRowProps {
  span: LaidSpan
  /** Position in the flattened run, used as the key into the loop's row table. */
  index: number
  /** Places the bar on the timeline. */
  scale: TimeScale
  showTokens: boolean
  selected: boolean
  dimmed: boolean
  expanded: boolean
  onToggle: (id: string) => void
  onSelect: (span: LaidSpan) => void
  /** Hands the playhead loop the elements it writes to each frame. */
  register: (index: number, handle: RowHandle | null) => void
}

/**
 * One span. Renders its finished state so the markup is complete without JavaScript; the loop then
 * rewrites `--p`, `data-state` and the two numbers to whatever the playhead says.
 */
export const TraceSpanRow = React.memo(function TraceSpanRow({
  span,
  index,
  scale,
  showTokens,
  selected,
  dimmed,
  expanded,
  onToggle,
  onSelect,
  register,
}: TraceSpanRowProps) {
  const steps = span.steps ?? []
  const last = latestStep(steps)
  const now = last ? stepText(last, span.live && last.kind === "llm") : ""
  const startPct = scale.pos(span.start) * 100
  const endPct = scale.pos(span.start + span.dur) * 100
  // Free space beside the bar, up to the idle breaks around it.
  const roomEnd = Math.min(100, ...scale.breaks.filter((b) => b.start >= span.start + span.dur).map((b) => scale.pos(b.start) * 100))
  const roomStart = Math.max(0, ...scale.breaks.filter((b) => b.end <= span.start).map((b) => scale.pos(b.end) * 100))
  const side = roomEnd - endPct >= 20 ? "right" : startPct - roomStart >= 20 ? "left" : "over"
  const Icon = KIND_ICON[span.kind ?? "tool"]
  const accent = span.kind === "agent" || span.kind === "model"
  const settled = span.status === "error" ? "error" : "done"
  const left = `${startPct}%`
  const width = `${endPct - startPct}%`

  return (
    <div
      ref={(node) => {
        register(
          index,
          node
            ? {
                el: node,
                meta: node.querySelector<HTMLElement>("[data-part='meta']"),
                dur: node.querySelector<HTMLElement>("[data-part='dur']"),
                status: node.querySelector<HTMLElement>("[data-part='status']"),
                span,
                lastP: 1,
                lastState: settled,
                lastMeta: metaText(span, 1, showTokens),
                lastDur: formatMs(span.dur),
              }
            : null
        )
      }}
      data-slot="trace-span"
      data-state={settled}
      data-selected={selected ? "true" : undefined}
      style={{ "--p": 1 } as React.CSSProperties}
      className={cn(
        "group/row relative flex h-[var(--row)] items-center px-[var(--pad)] transition-[background-color,opacity] duration-150",
        "data-[selected=true]:bg-muted/40 data-[state=running]:bg-muted/60",
        dimmed && "opacity-25"
      )}
    >
      {/* Guide rail: one hairline per ancestor, so a sub-agent's children read as inside it. */}
      {span.depth > 0 && (
        <div aria-hidden="true" className="pointer-events-none absolute inset-y-0 left-[var(--pad)]">
          {Array.from({ length: span.depth }, (_, d) => (
            <span key={d} className="bg-border absolute inset-y-0 w-px" style={{ left: `${d * 12 + 11}px` }} />
          ))}
        </div>
      )}

      {/* The live status in words. The loop rewrites it, so a screen reader never hears a row
          claim it succeeded while the playhead still has it queued. */}
      <span data-part="status" className="sr-only">
        {statusWord(span, settled)}
      </span>

      {/* Name gutter: the step-list chevron, then the name. */}
      <div
        className="flex w-[var(--gutter)] min-w-0 shrink-0 items-center"
        style={{ paddingLeft: `${span.depth * 12}px` }}
      >
      {steps.length > 0 ? (
        <button
          type="button"
          onClick={() => onToggle(span.id)}
          aria-expanded={expanded}
          aria-label={`${expanded ? "Hide" : "Show"} ${steps.length} steps`}
          className="text-muted-foreground hover:text-foreground hover:bg-muted focus-visible:ring-ring/50 -ml-1 flex size-5 shrink-0 cursor-pointer items-center justify-center rounded outline-none focus-visible:ring-[3px]"
        >
          <ChevronRight aria-hidden="true" className={cn("size-3.5 transition-transform", expanded && "rotate-90")} />
        </button>
      ) : (
        span.task && <span aria-hidden="true" className="-ml-1 w-5 shrink-0" />
      )}
      <button
        type="button"
        data-slot="trace-span-label"
        onClick={() => onSelect(span)}
        aria-label={`${span.actor ? `${actorLabel(span.actor)}: ` : ""}${span.title ?? span.label}${
          span.tag ? `, ${span.tag}` : ""
        }${span.status === "error" ? ", failed" : ""}${span.live ? ", running" : ""}, ${formatMs(span.dur)}${
          span.attempt != null && span.attempt > 1 ? `, attempt ${span.attempt}` : ""
        }`}
        title={[span.actor && actorLabel(span.actor), span.worker, span.title ?? span.label, span.tag, span.hint, now && `now: ${now}`]
          .filter(Boolean)
          .join(" · ")}
        className="hover:bg-muted focus-visible:ring-ring/50 flex min-w-0 flex-1 cursor-pointer items-center gap-1.5 rounded-md py-1 pr-2 pl-1 text-left outline-none focus-visible:ring-[3px]"
      >
        {span.actor ? (
          <>
            {/* In a narrow card the pill shrinks to its color so the title keeps the room. */}
            <span
              aria-hidden="true"
              className="actor-dot @md/trace:hidden size-2.5 shrink-0 rounded-full"
              style={actorStyle(span.color)}
            />
            <span
              className="actor-pill @max-md/trace:hidden max-w-[7.5rem] shrink-0 truncate rounded-full px-2 text-[11px] leading-[18px] font-medium"
              style={actorStyle(span.color)}
            >
              {actorLabel(span.actor)}
            </span>
          </>
        ) : (
          <Icon
            aria-hidden="true"
            className={cn(
              "text-muted-foreground group-data-[state=queued]/row:text-muted-foreground/60 size-3.5 shrink-0 transition-colors duration-200",
              accent && "group-data-[state=done]/row:text-primary group-data-[state=running]/row:text-primary"
            )}
          />
        )}
        {span.worker && (
          <span className="border-border text-muted-foreground shrink-0 rounded border px-1 font-mono text-[10px] leading-4">
            {span.worker}
          </span>
        )}
        {span.status === "error" && <CircleAlert aria-hidden="true" className="text-destructive size-3.5 shrink-0" />}
        {/* Queued rows step down in hue rather than opacity: 40% foreground would be ~2.8:1. */}
        <span
          className={cn(
            "text-foreground group-data-[state=queued]/row:text-muted-foreground min-w-0 truncate transition-colors duration-200",
            span.title != null ? "text-[13px]" : "font-mono text-xs"
          )}
        >
          {span.title ?? span.label}
        </span>
        {span.tag && <span className="text-muted-foreground shrink-0 text-[10px] leading-4">{span.tag}</span>}
        {span.hint && (
          <span className="text-muted-foreground bg-muted shrink-0 rounded px-1 font-mono text-[10px] leading-4">
            {span.hint}
          </span>
        )}
        {span.attempt != null && span.attempt > 1 && (
          <span className="border-border text-muted-foreground shrink-0 rounded-md border px-1 font-mono text-[10px] leading-4 tabular-nums">
            ×{span.attempt}
          </span>
        )}
      </button>
      </div>

      {/* Timeline column: the span's full extent as a ghost, filled up to the playhead. */}
      <div className="relative h-full flex-1">
        {/* Color says who, the outline says it failed, the stripes say it is still running. */}
        <div
          className={cn(
            "absolute top-1/2 min-w-[3px] -translate-y-1/2 overflow-hidden rounded-full",
            steps.length > 0 ? "h-3.5" : "h-2.5",
            span.status === "error" && "ring-destructive ring-2 ring-offset-1 ring-offset-card"
          )}
          style={{ left, width, ...(span.actor || steps.length > 0 ? actorStyle(span.color) : {}) }}
        >
          <span aria-hidden="true" className="bg-foreground/10 absolute inset-0" />
          <span
            aria-hidden="true"
            className={cn(
              "absolute inset-0 origin-left",
              span.actor || steps.length > 0
                ? cn(steps.length > 0 ? "task-fill" : "actor-fill", span.status === "cached" && "opacity-50")
                : span.status === "error"
                  ? "bg-foreground/35"
                  : accent && !span.title
                    ? "bg-primary"
                    : span.status === "cached"
                      ? "bg-foreground/25"
                      : "bg-foreground/35",
              span.live && "bar-live",
              span.status === "error" && "bar-failed"
            )}
            style={{ transform: "scaleX(var(--p,1))", ...(span.actor ? actorStyle(span.color) : {}) }}
          />
          {steps.length > 0 && (
            <span
              aria-hidden="true"
              className="absolute inset-0"
              style={{ clipPath: "inset(0 calc((1 - var(--p, 1)) * 100%) 0 0)" }}
            >
              <StepMarks steps={steps} from={span.start} to={span.start + span.dur} scale={scale} />
            </span>
          )}
          {span.status === "error" && (
            <span aria-hidden="true" className="bg-destructive absolute inset-y-0 right-0 w-1.5" />
          )}
        </div>
        {/* What the agent is doing (or did last): right of the bar when there is room before the next
            idle break, else left of it, else over whatever is there. */}
        {now && (
          <span
            className={cn(
              "text-muted-foreground group-data-[state=queued]/row:opacity-0 @max-md/trace:hidden pointer-events-none absolute top-1/2 max-w-[60%] -translate-y-1/2 truncate text-[11px] leading-4",
              side === "over" && "bg-card/90 z-10 rounded px-1"
            )}
            style={
              side === "right"
                ? { left: `calc(${endPct}% + 6px)`, maxWidth: `calc(${roomEnd - endPct}% - 8px)` }
                : side === "left"
                  ? { right: `calc(${100 - startPct}% + 6px)`, maxWidth: `calc(${startPct - roomStart}% - 8px)` }
                  : startPct > 38
                    ? { right: `calc(${100 - startPct}% + 6px)` }
                    : { right: `calc(${100 - endPct}% + 6px)` }
            }
          >
            {now}
          </span>
        )}
      </div>

      {/* Result column: what it returned, and how long it took. */}
      <div className="group-data-[state=queued]/row:opacity-0 flex w-[var(--meta)] shrink-0 items-center justify-end gap-1.5 pl-2 transition-opacity duration-200">
        {span.status === "error" && <CircleAlert aria-hidden="true" className="text-destructive size-3.5 shrink-0" />}
        {span.status === "cached" && <Zap aria-hidden="true" className="text-muted-foreground size-3 shrink-0" />}
        <span
          data-part="meta"
          className="text-muted-foreground @md/trace:inline hidden truncate font-mono text-[11px] tabular-nums"
        >
          {metaText(span, 1, showTokens)}
        </span>
        <span
          data-part="dur"
          className={cn(
            "shrink-0 font-mono text-[11px] tabular-nums",
            span.status === "error" ? "text-destructive" : "text-foreground/70"
          )}
        >
          {formatMs(span.dur)}
        </span>
      </div>
    </div>
  )
})

/** Units of work for the parallelism summary: task spans, else spans with an actor, else every span. */
function workUnits(rows: LaidSpan[]) {
  const tasks = rows.filter((r) => r.task)
  if (tasks.length > 0) return tasks
  const actors = rows.filter((r) => r.actor)
  return actors.length > 0 ? actors : rows
}

/** Running / done / failed counts, the peak overlap, and the concurrency curve as an SVG path
 *  in (0..1000 along the axis, count) space with y pointing down from `peak`. */
function parallelism(rows: LaidSpan[]) {
  const units = workUnits(rows)
  const events: [number, number][] = []
  let running = 0
  let failed = 0
  for (const u of units) {
    if (u.live) running++
    else if (u.status === "error") failed++
    events.push([u.start, 1], [u.start + u.dur, -1])
  }
  // Ends before starts at the same instant: back-to-back work is not parallel.
  events.sort((a, b) => a[0] - b[0] || a[1] - b[1])
  let n = 0
  let peak = 0
  const points: [number, number][] = [[0, 0]]
  for (const [t, d] of events) {
    points.push([t, n])
    n += d
    points.push([t, n])
    peak = Math.max(peak, n)
  }
  return {
    count: units.length,
    running,
    failed,
    done: units.length - running - failed,
    peak,
    path: (scale: TimeScale) => {
      const y = (v: number) => peak - v
      const x = (t: number) => Math.min(1, scale.pos(t)) * 1000
      const d = points.map(([t, v], i) => `${i ? "L" : "M"}${x(t)} ${y(v)}`).join(" ")
      return `${d} L1000 ${y(0)} Z`
    },
  }
}

/**
 * AgentTrace — an agent run on a time axis that you can scrub.
 *
 * Drag the timeline (or the rail below it) and the run replays: bars fill, statuses flip from queued to
 * running to done, token counts tick up, and scrubbing backwards un-runs it. Nested sub-agents indent,
 * parallel tool calls overlap, retries carry a `×n` chip. Every visual is derived from one playhead
 * time, so the component keeps no per-span state and writes one CSS variable per row per frame.
 *
 * Use it wherever a product has to answer "what did the agent actually do": run history, debug drawers,
 * shared traces. Pass `spans` and it renders — no chart library, no chat framework.
 */
export function AgentTrace({
  spans,
  duration,
  breaks,
  idleMs = 0,
  tags,
  runId = "run",
  title,
  status,
  selectedId,
  focusActor,
  model,
  defaultTime = 0,
  autoPlay = true,
  loop = false,
  speed = 1,
  holdMs = 900,
  showRuler = true,
  showTransport = true,
  showTokens = true,
  labelWidth,
  rowHeight = 34,
  onSpanSelect,
  className,
  style,
  ref,
  ...rest
}: AgentTraceProps) {
  const rootRef = React.useRef<HTMLDivElement>(null)
  const railRef = React.useRef<HTMLDivElement>(null)
  const clockRef = React.useRef<HTMLSpanElement>(null)
  const statusRef = React.useRef<HTMLSpanElement>(null)
  const rowsRef = React.useRef<(RowHandle | null)[]>([])
  const timeRef = React.useRef(defaultTime)
  const playingRef = React.useRef(false)
  const seekRef = React.useRef<(ms: number) => void>(() => {})
  const runRef = React.useRef<() => void>(() => {})
  const haltRef = React.useRef<() => void>(() => {})
  const [playing, setPlaying] = React.useState(false)
  const [selectedOwn, setSelected] = React.useState<string | null>(null)
  const selected = selectedId !== undefined ? selectedId : selectedOwn
  // Name gutter: dragged width, else labelWidth, else 40% of the card.
  const [cardWidth, setCardWidth] = React.useState(0)
  const [dragWidth, setDragWidth] = React.useState<number | null>(null)
  useIsomorphicLayoutEffect(() => {
    const el = rootRef.current
    if (!el || typeof ResizeObserver === "undefined") return
    const ro = new ResizeObserver(([e]) => setCardWidth(e?.contentRect.width ?? 0))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  const maxGutter = Math.max(160, cardWidth * 0.7)
  const gutterWidth = Math.round(
    clamp(dragWidth ?? labelWidth ?? (cardWidth > 0 ? cardWidth * 0.4 : 200), 120, maxGutter)
  )
  const statusOpt = React.useRef(status)
  statusOpt.current = status

  const rows = React.useMemo(() => layout(spans), [spans])
  const total = React.useMemo(
    () => Math.max(1, duration ?? rows.reduce((max, s) => Math.max(max, s.end), 0)),
    [rows, duration]
  )
  // Width of the timeline column, from the same card-width steps as --gutter and --meta below.
  const trackWidth =
    Math.max(80, cardWidth - 24 - (cardWidth >= 448 ? gutterWidth + 144 : cardWidth >= 320 ? 132 + 80 : 96 + 60))
  const scale = React.useMemo(() => timeScale(total, breaks, BREAK_PX / trackWidth), [total, breaks, trackWidth])
  const ticks = React.useMemo(() => {
    const step = niceStep(scale.drawn)
    const out: { t: number; pos: number }[] = []
    const add = (from: number, to: number) => {
      for (let t = Math.max(1, Math.ceil(from / step)) * step; t < to; t += step) {
        const pos = scale.pos(t)
        // Across a break, the next round tick can land on top of the last one.
        if (out.length === 0 || (pos - out[out.length - 1]!.pos) * trackWidth >= 44) out.push({ t, pos })
      }
    }
    let at = 0
    for (const b of scale.breaks) {
      add(at, b.start)
      at = b.end
    }
    add(at, total)
    return out
  }, [scale, total, trackWidth])

  // The loop reads props through this ref, so knobs apply live without restarting it. Written in an
  // effect rather than during render: effects still run before the browser paints the next frame.
  const opts = React.useRef({ loop, speed, holdMs, showTokens, total, scale })
  useIsomorphicLayoutEffect(() => {
    opts.current = { loop, speed, holdMs, showTokens, total, scale }
  })

  const registerRow = React.useCallback((index: number, handle: RowHandle | null) => {
    rowsRef.current[index] = handle
  }, [])

  useIsomorphicLayoutEffect(() => {
    const root = rootRef.current
    if (!root) return
    const media = window.matchMedia("(prefers-reduced-motion: reduce)")
    let raf = 0
    let last = 0
    let holdUntil = 0
    let onScreen = true
    let ariaAt = -1

    let lastT = ""
    let lastRun = ""
    const paint = () => {
      const t = timeRef.current
      const o = opts.current
      const at = o.scale.pos(t)
      const ratio = at.toFixed(5)
      if (ratio !== lastT) {
        root.style.setProperty("--t", ratio)
        lastT = ratio
      }

      for (const row of rowsRef.current) {
        if (!row) continue
        const { span } = row
        const p = span.dur > 0 ? clamp((t - span.start) / span.dur, 0, 1) : t >= span.start ? 1 : 0
        // The fill follows the axis (a bar can cross a break); the numbers below follow real time.
        const from = o.scale.pos(span.start)
        const width = o.scale.pos(span.start + span.dur) - from
        const fill = width > 0 ? clamp((at - from) / width, 0, 1) : p
        if (fill !== row.lastP) {
          row.el.style.setProperty("--p", fill.toFixed(4))
          row.lastP = fill
        }
        const state = t < span.start ? "queued" : p < 1 ? "running" : span.status === "error" ? "error" : "done"
        if (state !== row.lastState) {
          row.el.dataset.state = state
          if (row.status) row.status.textContent = statusWord(span, state)
          row.lastState = state
        }
        const dur = state === "queued" ? "" : formatMs(span.dur * p)
        if (row.dur && dur !== row.lastDur) {
          row.dur.textContent = dur
          row.lastDur = dur
        }
        const meta = state === "queued" ? "" : metaText(span, p, o.showTokens)
        if (row.meta && meta !== row.lastMeta) {
          row.meta.textContent = meta
          row.lastMeta = meta
        }
      }

      // The transport clock is a timecode: one fixed precision on both sides so digits do not jitter.
      if (clockRef.current) clockRef.current.textContent = 
          // With idle time left out of the picture, the summary gives the total, split in two.
          o.scale.breaks.length > 0 ? formatClock(t, o.total) : `${formatClock(t, o.total)} / ${formatClock(o.total, o.total)}`
      // The chip describes the run at the playhead, not the transport: at 6.4s of a 10.4s run the
      // agent was still working, whether or not the replay happens to be paused.
      const runState = t >= o.total ? "complete" : "running"
      if (runState !== lastRun) {
        root.dataset.run = runState
        // A real outcome from the caller wins over the replay position.
        if (statusRef.current && !statusOpt.current)
          statusRef.current.textContent = runState === "complete" ? "Completed" : "Running"
        lastRun = runState
      }

      // Only announce a value the user asked for: ten announcements a second while the run plays
      // would be a wall of speech on a focusable slider.
      const rail = playingRef.current ? null : railRef.current
      const decis = Math.round(t / 100)
      if (rail && decis !== ariaAt) {
        ariaAt = decis
        rail.setAttribute("aria-valuenow", String(Math.round(t)))
        rail.setAttribute("aria-valuetext", `${formatMs(t)} of ${formatMs(o.total)}`)
      }
    }

    const frame = (now: number) => {
      raf = 0
      const o = opts.current
      const dt = Math.min(now - (last || now), 100) // clamp the jump after a hidden tab or a long frame
      last = now
      if (holdUntil > 0) {
        if (now >= holdUntil) {
          holdUntil = 0
          timeRef.current = 0
        }
      } else {
        // Steps along the axis, so the replay crosses a break as fast as it is wide.
        const next = o.scale.pos(timeRef.current) + (dt * o.speed) / o.scale.drawn
        timeRef.current = next >= 1 ? o.total : o.scale.time(next)
        if (timeRef.current >= o.total) {
          timeRef.current = o.total
          if (o.loop) holdUntil = now + o.holdMs
          else {
            playingRef.current = false
            setPlaying(false)
          }
        }
      }
      paint()
      if (playingRef.current) raf = requestAnimationFrame(frame)
    }

    const start = () => {
      if (raf || !playingRef.current || !onScreen || document.hidden) return
      last = 0
      raf = requestAnimationFrame(frame)
    }
    const halt = () => {
      cancelAnimationFrame(raf)
      raf = 0
    }

    runRef.current = start
    haltRef.current = halt
    seekRef.current = (ms: number) => {
      timeRef.current = clamp(ms, 0, opts.current.total)
      holdUntil = 0
      last = 0
      paint()
    }

    if (media.matches) {
      // Reduced motion: show the finished run and never animate it. Pressing play still works.
      timeRef.current = opts.current.total
    } else if (autoPlay) {
      playingRef.current = true
      setPlaying(true)
    }
    paint()

    const onVisibility = () => (document.hidden ? halt() : start())
    const onMedia = () => {
      if (!media.matches) return
      playingRef.current = false
      setPlaying(false)
      halt()
      seekRef.current(opts.current.total)
    }
    const io = new IntersectionObserver(
      ([entry]) => {
        onScreen = entry?.isIntersecting ?? true
        if (onScreen) start()
        else halt()
      },
      { threshold: 0 }
    )

    io.observe(root)
    document.addEventListener("visibilitychange", onVisibility)
    media.addEventListener("change", onMedia)
    start()

    return () => {
      halt()
      io.disconnect()
      document.removeEventListener("visibilitychange", onVisibility)
      media.removeEventListener("change", onMedia)
      runRef.current = () => {}
      haltRef.current = () => {}
      seekRef.current = () => {}
    }
    // Mount-only: everything the loop needs is read through `opts`, and the effects below re-seek.
  }, [autoPlay])

  // A new run, or a knob that changes what the rows say, repaints at the current playhead.
  useIsomorphicLayoutEffect(() => {
    rowsRef.current.length = rows.length
    seekRef.current(timeRef.current)
  }, [rows, total, scale, showTokens, rowHeight, gutterWidth])

  // Moving the `defaultTime` knob seeks. The mount pass is skipped on purpose: the effect above has
  // already placed the playhead, and under reduced motion it belongs at the end of the run, not here.
  const appliedDefault = React.useRef(defaultTime)
  useIsomorphicLayoutEffect(() => {
    if (appliedDefault.current === defaultTime) return
    appliedDefault.current = defaultTime
    seekRef.current(defaultTime)
  }, [defaultTime])

  const togglePlay = () => {
    const next = !playingRef.current
    if (next && timeRef.current >= total) timeRef.current = 0
    playingRef.current = next
    setPlaying(next)
    seekRef.current(timeRef.current)
    if (next) runRef.current()
    else haltRef.current()
  }

  // `data-inset` lets the transport rail account for the padding around its visible track, so the
  // thumb lands exactly under the cursor at both ends.
  const scrubFrom = (clientX: number, el: HTMLElement) => {
    const inset = Number(el.dataset.inset ?? 0)
    const rect = el.getBoundingClientRect()
    const width = rect.width - inset * 2
    if (width > 0) seekRef.current(scale.time(clamp((clientX - rect.left - inset) / width, 0, 1)))
  }
  const onScrubDown = (e: React.PointerEvent<HTMLElement>) => {
    e.currentTarget.setPointerCapture(e.pointerId)
    scrubFrom(e.clientX, e.currentTarget)
  }
  const onScrubMove = (e: React.PointerEvent<HTMLElement>) => {
    if (e.currentTarget.hasPointerCapture(e.pointerId)) scrubFrom(e.clientX, e.currentTarget)
  }
  const onScrubUp = (e: React.PointerEvent<HTMLElement>) => {
    if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
  }

  const onRailKeyDown = (e: React.KeyboardEvent) => {
    const step = 1 / 50 // of the axis
    const delta: Record<string, number> = {
      ArrowRight: step,
      ArrowUp: step,
      ArrowLeft: -step,
      ArrowDown: -step,
      PageUp: step * 10,
      PageDown: step * -10,
    }
    if (e.key === "Home") seekRef.current(0)
    else if (e.key === "End") seekRef.current(total)
    else if (e.key in delta) seekRef.current(scale.time(clamp(scale.pos(timeRef.current) + (delta[e.key] ?? 0), 0, 1)))
    else return
    e.preventDefault()
  }

  const onSpanSelectRef = React.useRef(onSpanSelect)
  onSpanSelectRef.current = onSpanSelect
  // Selecting a row only selects it: seeking would rewind the replay and make
  // finished spans look queued ("0ms", gray).
  const selectSpan = React.useCallback((span: LaidSpan) => {
    setSelected(span.id)
    onSpanSelectRef.current?.(span)
  }, [])
  const focusKey = focusActor ? actorKey(focusActor) : null
  const [expanded, setExpanded] = React.useState<ReadonlySet<string>>(() => new Set())
  const toggleSteps = React.useCallback(
    (id: string) =>
      setExpanded((cur) => {
        const next = new Set(cur)
        if (!next.delete(id)) next.add(id)
        return next
      }),
    []
  )
  const parallel = React.useMemo(() => parallelism(rows), [rows])

  // The ruler, the gridlines, the playhead and the scrub surface all use this one box,
  // so everything lines up with the bars between the name gutter and the result column.
  const trackBox = "absolute left-[calc(var(--gutter)+var(--pad))] right-[calc(var(--meta)+var(--pad))]"

  return (
    <div
      ref={(node) => {
        rootRef.current = node
        if (typeof ref === "function") ref(node)
        else if (ref) ref.current = node
      }}
      data-slot="agent-trace"
      style={
        {
          "--label-w": `${gutterWidth}px`,
          "--row": `${rowHeight}px`,
          "--pad": "0.75rem",
          // Consumer styles merge on top, but they can no longer wipe the variables the layout needs.
          ...style,
        } as React.CSSProperties
      }
      className={cn(
        "group/trace @container/trace bg-card text-card-foreground border-border w-full overflow-hidden rounded-xl border shadow-sm",
        className
      )}
      {...rest}
    >
      {/* Header: which run this is, and where the playhead stands in it. */}
      <div data-slot="trace-header" className="border-border flex items-center gap-2.5 border-b px-3 py-2.5">
        <span
          aria-hidden="true"
          className="bg-muted-foreground/40 group-data-[run=running]/trace:bg-primary size-1.5 shrink-0 rounded-full transition-colors duration-300"
        />
        {title ? (
          <>
            <span className="text-foreground min-w-0 truncate text-[13px] leading-tight font-medium" title={title}>
              {title}
            </span>
            {tags?.map((tag) => (
              <span key={tag} className="bg-muted text-muted-foreground max-w-[10rem] shrink-0 truncate rounded px-1.5 text-[11px] leading-4">
                {tag}
              </span>
            ))}
            <span className="text-muted-foreground shrink-0 font-mono text-[11px] leading-none">{runId}</span>
          </>
        ) : (
          <span className="text-foreground font-mono text-[13px] leading-none font-medium">{runId}</span>
        )}
        <span className="text-muted-foreground @sm/trace:inline hidden truncate text-xs leading-none">
          {model ? `${model} · ` : ""}
          {rows.length} spans
        </span>
        <span
          ref={statusRef}
          className={cn(
            "ml-auto shrink-0 rounded-full border px-2 py-0.5 font-mono text-[11px] leading-4",
            STATUS_BADGE[status ?? "completed"].className
          )}
        >
          {STATUS_BADGE[status ?? "completed"].text}
        </span>
      </div>

      {/* Parallelism: how many units of work run, finished and failed, and the most at once. */}
      {(parallel.count > 1 || scale.breaks.length > 0) && (
        <div data-slot="trace-summary" className="border-border text-muted-foreground flex flex-wrap items-center gap-x-2 border-b px-3 py-1.5 text-xs tabular-nums">
          <span className={cn(parallel.running > 0 && "text-primary font-medium")}>{parallel.running} running</span>
          <span aria-hidden="true">·</span>
          <span>{parallel.done} done</span>
          <span aria-hidden="true">·</span>
          <span className={cn(parallel.failed > 0 && "text-destructive font-medium")}>{parallel.failed} failed</span>
          <span aria-hidden="true">·</span>
          <span>
            peak <span className="text-foreground font-medium">{parallel.peak}</span> parallel
          </span>
          {scale.breaks.length > 0 && (
            <span className="ml-auto" title={`${formatSpan(total)} from start to end`}>
              <span className="text-foreground font-medium">{formatSpan(total - idleMs)}</span> · {formatIdle(idleMs)}
            </span>
          )}
        </div>
      )}

      <div
        className={cn(
          "relative",
          // The gutter and result columns answer to the card's own width, not the viewport:
          // this drops into a 320px debug drawer as readably as into a full-width page.
          "[--gutter:96px] [--meta:3.75rem]",
          "@xs/trace:[--gutter:132px] @xs/trace:[--meta:5rem]",
          "@md/trace:[--gutter:var(--label-w)] @md/trace:[--meta:9rem]"
        )}
      >
        {/* Ruler — the only place the time axis is written down, and a scrub surface itself. */}
        {showRuler && (
          <div
            data-slot="trace-ruler"
            onPointerDown={onScrubDown}
            onPointerMove={onScrubMove}
            onPointerUp={onScrubUp}
            className="border-border @max-sm/trace:hidden relative h-7 cursor-ew-resize touch-none border-b select-none"
          >
            <div className={cn(trackBox, "inset-y-0")}>
              {ticks.map(({ t, pos }) => (
                <span
                  key={t}
                  className="text-muted-foreground absolute top-2 -translate-x-1/2 font-mono text-[10px] leading-none tabular-nums"
                  style={{ left: `${pos * 100}%` }}
                >
                  {formatSpan(t)}
                </span>
              ))}
            </div>
          </div>
        )}

        {/* Concurrency: units of work running over time. */}
        {parallel.peak > 1 && (
          <div
            data-slot="trace-concurrency"
            className="border-border relative h-6 border-b"
            title={`At most ${parallel.peak} running at once`}
          >
            <span className="text-muted-foreground absolute top-1/2 left-[var(--pad)] -translate-y-1/2 text-[10px] leading-none">
              running
            </span>
            <div className={cn(trackBox, "inset-y-1")}>
              <svg aria-hidden="true" className="block h-full w-full" viewBox={`0 0 1000 ${parallel.peak}`} preserveAspectRatio="none">
                <path d={parallel.path(scale)} className="fill-primary/20 stroke-primary" strokeWidth={1} vectorEffect="non-scaling-stroke" />
              </svg>
            </div>
            <span className="text-muted-foreground absolute top-0.5 right-[var(--pad)] font-mono text-[10px] leading-none tabular-nums">
              {parallel.peak}
            </span>
          </div>
        )}

        <div className="relative py-1">
          {showRuler && (
            <div aria-hidden="true" className={cn(trackBox, "@max-sm/trace:hidden inset-y-0")}>
              {ticks.map(({ t, pos }) => (
                <span
                  key={t}
                  className="bg-border/60 absolute inset-y-0 w-px"
                  style={{ left: `${pos * 100}%` }}
                />
              ))}
            </div>
          )}

          <ol aria-label={`Spans in ${runId}`} className="relative">
            {rows.map((span, i) => {
              const dimmed = focusKey != null && (span.actor ? actorKey(span.actor) : "") !== focusKey
              const open = expanded.has(span.id) && (span.steps?.length ?? 0) > 0
              return (
                <li key={span.id}>
                  <TraceSpanRow
                    span={span}
                    index={i}
                    scale={scale}
                    showTokens={showTokens}
                    selected={selected === span.id}
                    dimmed={dimmed}
                    expanded={open}
                    onToggle={toggleSteps}
                    onSelect={selectSpan}
                    register={registerRow}
                  />
                  {open && (
                    <div
                      className={cn("bg-card relative z-20 border-y px-[var(--pad)] py-1.5", dimmed && "opacity-25")}
                      style={{ paddingLeft: `calc(var(--pad) + ${span.depth * 12 + 20}px)` }}
                    >
                      <StepList steps={span.steps!} from={span.start} live={span.live} className="max-w-3xl" />
                    </div>
                  )}
                </li>
              )
            })}
          </ol>

          {/* Idle breaks: the axis is cut here. */}
          <div className={cn(trackBox, "pointer-events-none inset-y-0")}>
            {scale.breaks.map((b) => (
              <div
                key={b.start}
                data-slot="trace-break"
                className="idle-break absolute inset-y-0 flex justify-center overflow-hidden border-x border-dashed pt-11"
                style={{ left: `${scale.pos(b.start) * 100}%`, width: `${(scale.pos(b.end) - scale.pos(b.start)) * 100}%` }}
              >
                <span className="text-foreground bg-card h-fit rotate-180 rounded py-1 text-[11px] leading-none font-medium whitespace-nowrap [writing-mode:vertical-rl]">
                  {formatIdle(b.end - b.start)}
                </span>
              </div>
            ))}
          </div>

          {/* Playhead: one transform, driven by `--t` on the root. */}
          <div aria-hidden="true" className={cn(trackBox, "pointer-events-none inset-y-0")}>
            <div className="relative h-full w-full" style={{ transform: "translateX(calc(var(--t,0) * 100%))" }}>
              <span className="bg-primary/70 absolute inset-y-0 w-px" />
              <span className="bg-primary absolute top-0 size-1.5 -translate-x-[2.5px] rotate-45" />
            </div>
          </div>

          {/* Drag the gutter edge to resize the name column. */}
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize span names"
            aria-valuenow={gutterWidth}
            aria-valuemin={120}
            aria-valuemax={Math.round(maxGutter)}
            tabIndex={0}
            onPointerDown={(e) => {
              e.currentTarget.setPointerCapture(e.pointerId)
              e.stopPropagation()
            }}
            onPointerMove={(e) => {
              if (!e.currentTarget.hasPointerCapture(e.pointerId)) return
              const rect = rootRef.current?.getBoundingClientRect()
              if (rect) setDragWidth(clamp(e.clientX - rect.left - 12, 120, maxGutter))
            }}
            onPointerUp={(e) => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
            }}
            onDoubleClick={() => setDragWidth(null)}
            onKeyDown={(e) => {
              const d = e.key === "ArrowLeft" ? -16 : e.key === "ArrowRight" ? 16 : 0
              if (!d) return
              e.preventDefault()
              setDragWidth(clamp(gutterWidth + d, 120, maxGutter))
            }}
            className="hover:bg-primary/30 focus-visible:bg-primary/40 @max-md/trace:hidden absolute inset-y-0 z-10 w-1.5 -translate-x-1/2 cursor-col-resize touch-none outline-none select-none"
            style={{ left: "calc(var(--gutter) + var(--pad))" }}
          />

          {/* Drag anywhere in the run to move the playhead. */}
          <div
            data-slot="trace-scrub"
            onPointerDown={onScrubDown}
            onPointerMove={onScrubMove}
            onPointerUp={onScrubUp}
            className={cn(trackBox, "inset-y-0 cursor-ew-resize touch-none select-none")}
          />
        </div>
      </div>

      {showTransport && (
        <div className="border-border flex items-center gap-3 border-t px-3 py-2">
          <button
            type="button"
            data-slot="cta-primary"
            onClick={togglePlay}
            aria-label={playing ? "Pause replay" : "Play replay"}
            className={cn(
              "bg-primary text-primary-foreground focus-visible:ring-ring/50 relative flex size-9 shrink-0 cursor-pointer items-center justify-center rounded-full",
              "shadow-sm transition-[transform,box-shadow] duration-150 outline-none hover:shadow-md focus-visible:ring-[3px] active:scale-[0.98]",
              // The disc stays 36px; the touch target is 44px, per accessibility.md.
              "before:absolute before:-inset-1 before:content-['']"
            )}
          >
            {playing ? (
              <Pause aria-hidden="true" className="size-3.5 fill-current" />
            ) : (
              <Play aria-hidden="true" className="size-3.5 translate-x-px fill-current" />
            )}
          </button>

          <div
            ref={railRef}
            role="slider"
            tabIndex={0}
            aria-label="Playhead"
            aria-valuemin={0}
            aria-valuemax={Math.round(total)}
            aria-valuenow={Math.round(clamp(defaultTime, 0, total))}
            data-inset="6"
            onPointerDown={onScrubDown}
            onPointerMove={onScrubMove}
            onPointerUp={onScrubUp}
            onKeyDown={onRailKeyDown}
            className="focus-visible:ring-ring/50 relative h-9 flex-1 cursor-ew-resize touch-none rounded-md outline-none select-none focus-visible:ring-[3px]"
          >
            <div className="bg-foreground/10 absolute inset-x-1.5 top-1/2 h-1 -translate-y-1/2 overflow-hidden rounded-full">
              <div
                aria-hidden="true"
                className="bg-primary h-full w-full origin-left"
                style={{ transform: "scaleX(var(--t,0))" }}
              />
            </div>
            <div aria-hidden="true" className="pointer-events-none absolute inset-y-0 right-1.5 left-1.5">
              <div className="relative h-full w-full" style={{ transform: "translateX(calc(var(--t,0) * 100%))" }}>
                <span className="bg-primary border-card absolute top-1/2 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 shadow-sm" />
              </div>
            </div>
          </div>

          <span
            ref={clockRef}
            className="text-muted-foreground w-[7rem] shrink-0 text-right font-mono text-[11px] tabular-nums"
          />
        </div>
      )}
    </div>
  )
}

export default AgentTrace
