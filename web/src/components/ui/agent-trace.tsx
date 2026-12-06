"use client"

// Started from the "Agent Trace" component by n1m4mz on 21st.dev
// (https://21st.dev/@n1m4mz/components/agent-trace), since changed substantially.
// See THIRD_PARTY_NOTICES.md.

import * as React from "react"
import { ChevronRight, CircleAlert, Sparkles, Zap } from "lucide-react"
import { actorKey, actorLabel, actorStyle } from "@/lib/actor"
import { latestStep, stepText, type TraceStep } from "@/components/ui/agent-steps"
import { iconFor, modelLabel, SpanIcon, type IconSubject, bashCommandWords } from "@/lib/span-icons"
import { formatIdle, timeScale, type TimeBreak, type TimeScale } from "@/lib/timescale"
import { cn } from "@/lib/utils"

export type SpanKind = "agent" | "model" | "tool" | "io"

export type SpanStatus = "ok" | "error" | "cached"

export interface TraceSpan {
  id: string
  label: string
  start: number
  end: number
  kind?: SpanKind
  status?: SpanStatus
  parentId?: string
  detail?: string
  tokens?: number
  attempt?: number
  hint?: string
  actor?: string
  color?: string
  title?: string
  tag?: string
  live?: boolean
  task?: boolean
  worker?: string
  service?: string
  steps?: TraceStep[]
}

export type TraceRunStatus = "running" | "failed" | "completed"

export interface AgentTraceProps extends React.ComponentProps<"div"> {
  spans: TraceSpan[]
  duration?: number
  breaks?: TimeBreak[]
  idleMs?: number
  tags?: string[]
  runId?: string
  title?: string
  status?: TraceRunStatus
  errors?: number
  selectedId?: string | null
  focusActor?: string | null
  model?: string
  defaultTime?: number
  showRuler?: boolean
  labelWidth?: number
  rowHeight?: number
  onSpanSelect?: (span: TraceSpan) => void
  onStepSelect?: (step: TraceStep, task: TraceSpan) => void
}

const S = 1000
const M = 60 * S
const H = 60 * M
const NICE_TICKS = [50, 100, 250, 500, S, 2 * S, 5 * S, 10 * S, 15 * S, 30 * S, M, 2 * M, 5 * M, 10 * M, 15 * M, 30 * M, H, 2 * H, 3 * H, 6 * H, 12 * H, 24 * H]

export const niceStep = (total: number) => NICE_TICKS.find((t) => total / t <= 8) ?? Math.ceil(total / 8 / (24 * H)) * 24 * H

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

const formatMs = (ms: number) =>
  ms < 1000 ? `${Math.round(ms)}ms` : ms < 60_000 ? `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)}s` : formatSpan(ms)

const formatCount = (n: number) =>
  n < 1000 ? String(n) : n < 1e6 ? `${(n / 1000).toFixed(n < 100_000 ? 1 : 0)}k` : `${(n / 1e6).toFixed(n < 1e8 ? 1 : 0)}M`

const STATUS_BADGE: Record<TraceRunStatus, string> = { running: "Live", failed: "Failed", completed: "Completed" }

const BREAK_PX = 22
const OVERSCAN = 8

const clamp = (v: number, lo: number, hi: number) => (v < lo ? lo : v > hi ? hi : v)

interface SpanNode {
  span: TraceSpan
  kids: SpanNode[]
  steps: TraceStep[]
}

function buildTree(spans: TraceSpan[]): SpanNode[] {
  const ids = new Set(spans.map((s) => s.id))
  const byParent = new Map<string, TraceSpan[]>()
  for (const s of spans) {
    const key = s.parentId && s.parentId !== s.id && ids.has(s.parentId) ? s.parentId : ""
    const list = byParent.get(key)
    if (list) list.push(s)
    else byParent.set(key, [s])
  }
  const seen = new Set<string>()
  const sorted = (list: TraceSpan[] | undefined) => (list ?? []).slice().sort((a, b) => a.start - b.start)
  const make = (s: TraceSpan): SpanNode => {
    seen.add(s.id)
    const node: SpanNode = { span: s, kids: [], steps: s.steps ?? [] }
    for (const k of sorted(byParent.get(s.id))) if (!seen.has(k.id)) node.kids.push(make(k))
    return node
  }
  const roots: SpanNode[] = []
  for (const s of sorted(byParent.get(""))) if (!seen.has(s.id)) roots.push(make(s))
  for (const s of spans) if (!seen.has(s.id)) roots.push(make(s))
  return roots
}

interface Row {
  key: string
  depth: number
  node: SpanNode
  step?: TraceStep
  start: number
  end: number
  expandable: boolean
  expanded: boolean
  hidden: number
  parentIndex: number
  slowest: boolean
  pos: number
  size: number
}

type Item = { node: SpanNode; step?: TraceStep; start: number }

const defaultOpen = (n: SpanNode) => n.steps.length === 0

function childItems(n: SpanNode, open: boolean): Item[] {
  const kids = n.kids.map((k): Item => ({ node: k, start: k.span.start }))
  if (n.steps.length === 0) return open ? kids : []
  if (!open) return kids
  const out: Item[] = []
  let i = 0
  for (const st of n.steps) {
    while (i < kids.length && kids[i]!.start <= st.start) out.push(kids[i++]!)
    out.push({ node: n, step: st, start: st.start })
  }
  while (i < kids.length) out.push(kids[i++]!)
  return out
}

function flatten(roots: SpanNode[], flipped: ReadonlySet<string>): Row[] {
  const out: Row[] = []
  const emit = (items: Item[], depth: number, parentIndex: number, rank: boolean) => {
    let best = -1
    let bestDur = -1
    items.forEach((it, i) => {
      const idx = out.length
      let dur: number
      if (it.step) {
        const st = it.step
        dur = st.end - st.start
        out.push({ key: st.id, depth, node: it.node, step: st, start: st.start, end: st.end, expandable: false, expanded: false, hidden: 0, parentIndex, slowest: false, pos: i + 1, size: items.length })
      } else {
        const n = it.node
        const open = defaultOpen(n) !== flipped.has(n.span.id)
        const expandable = n.kids.length > 0 || n.steps.length > 0
        const kids = childItems(n, open)
        dur = n.span.end - n.span.start
        out.push({
          key: n.span.id,
          depth,
          node: n,
          start: n.span.start,
          end: n.span.end,
          expandable,
          expanded: expandable && open,
          hidden: open ? 0 : n.steps.length || n.kids.length,
          parentIndex,
          slowest: false,
          pos: i + 1,
          size: items.length,
        })
        emit(kids, depth + 1, idx, open && kids.length >= 2)
      }
      if (rank && dur > bestDur) {
        best = idx
        bestDur = dur
      }
    })
    if (best >= 0) out[best]!.slowest = true
  }
  emit(roots.map((n) => ({ node: n, start: n.span.start })), 0, -1, false)
  return out
}

type Tone = "llm" | "tool" | "other" | "error"

interface Seg {
  left: number
  width: number
  tone: Tone
}

function collectSteps(n: SpanNode, out: TraceStep[] = []): TraceStep[] {
  out.push(...n.steps)
  for (const k of n.kids) collectSteps(k, out)
  return out
}

const stepTone = (st: TraceStep): Tone => (st.status === "error" ? "error" : st.kind === "llm" ? "llm" : st.kind === "tool" ? "tool" : "other")
const spanTone = (s: TraceSpan): Tone => (s.status === "error" ? "error" : s.kind === "model" ? "llm" : s.kind === "tool" ? "tool" : "other")

function segments(n: SpanNode, scale: TimeScale, trackWidth: number): Seg[] {
  const from = scale.pos(n.span.start)
  const width = scale.pos(n.span.end) - from
  if (width <= 0) return []
  const parts = n.steps.length
    ? n.steps.map((st) => ({ start: st.start, end: st.end, tone: stepTone(st) }))
    : (() => {
        const steps = collectSteps(n)
        return steps.length
          ? steps.map((st) => ({ start: st.start, end: st.end, tone: stepTone(st) }))
          : n.kids.map((k) => ({ start: k.span.start, end: k.span.end, tone: spanTone(k.span) }))
      })()
  parts.sort((a, b) => a.start - b.start)
  const px = 1 / Math.max(1, trackWidth)
  const merged: { l: number; r: number; tone: Tone }[] = []
  for (const p of parts) {
    const l = scale.pos(p.start)
    const r = Math.max(l + px, scale.pos(p.end))
    const cur = merged[merged.length - 1]
    if (cur && cur.tone === p.tone && l - cur.r <= 1.5 * px) cur.r = Math.max(cur.r, r)
    else merged.push({ l, r, tone: p.tone })
  }
  return merged.map((m) => ({ left: ((m.l - from) / width) * 100, width: ((m.r - m.l) / width) * 100, tone: m.tone }))
}

const FILE_TOOLS = new Set(["Read", "Edit", "MultiEdit", "Write", "NotebookEdit", "NotebookRead"])

function shortCommand(cmd: string): string {
  const out: string[] = []
  for (const w of bashCommandWords(cmd)) {
    if (out.length >= 3 || /^[<>|]/.test(w) || w === "-" || (out.length >= 2 && /^[-/'"$.~]/.test(w))) break
    out.push(w.length > 28 ? `${w.slice(0, 27)}…` : w)
  }
  return out.join(" ") || cmd.slice(0, 40)
}

function stepTitle(st: TraceStep): string {
  if (st.kind === "llm") return modelLabel(st.name)
  if (st.kind === "tool") {
    if (st.name.startsWith("mcp__")) {
      const tool = st.name.split("__").slice(2).join(" ").replace(/_/g, " ")
      return tool ? tool.charAt(0).toUpperCase() + tool.slice(1) : st.name
    }
    if (!st.arg) return st.name
    if (st.name === "Bash") return shortCommand(st.arg)
    if (FILE_TOOLS.has(st.name)) return `${st.name} ${st.arg}`
    return `${st.name} ${st.arg.length > 40 ? `${st.arg.slice(0, 39)}…` : st.arg}`
  }
  return stepText(st)
}

function subjectOf(row: Row): IconSubject {
  const { step, node } = row
  const s = node.span
  if (step) return { kind: step.kind === "llm" ? "llm" : step.kind === "tool" ? "tool" : undefined, name: step.name, arg: step.arg }
  if (s.actor) return { kind: "agent", actor: s.actor, service: s.service }
  return { kind: s.kind, name: s.label, service: s.service }
}

const countTasks = (n: SpanNode): number => n.kids.reduce((c, k) => c + (k.span.task ? 1 : 0) + countTasks(k), 0)

interface RowView {
  name: string
  muted: string
  subject: IconSubject
  live: boolean
  failed: boolean
  tone: "neutral" | "llm" | "tool"
  meta: string
  tooltip: string
}

function viewOf(row: Row): RowView {
  const { step, node } = row
  const s = node.span
  const subject = subjectOf(row)
  const info = iconFor(subject)
  if (step) {
    const name = stepTitle(step)
    const tokens = step.kind === "llm" && step.tokens ? ` · ${formatCount(step.tokens)} tok` : ""
    return {
      name,
      muted: info.label && info.label !== name && !name.startsWith(info.label) ? info.label : "",
      subject,
      live: step.status === "running",
      failed: step.status === "error",
      tone: step.kind === "llm" ? "llm" : step.kind === "tool" ? "tool" : "neutral",
      meta: `${formatMs(step.end - step.start)}${tokens}`,
      tooltip: [stepText(step), step.kind === "tool" && step.arg && step.arg !== stepTitle(step) ? step.arg : "", step.status === "error" ? "failed" : "", formatMs(step.end - step.start), step.tokens ? `${step.tokens.toLocaleString("en-US")} tokens` : ""]
        .filter(Boolean)
        .join(" · "),
    }
  }
  const name = s.title ?? s.label
  const tasks = s.actor ? 0 : countTasks(node)
  const muted = s.actor
    ? [actorLabel(s.actor), s.tag].filter(Boolean).join(" · ")
    : (s.detail ?? (tasks > 0 ? `${tasks} ${tasks === 1 ? "task" : "tasks"}` : info.label !== name ? info.label : ""))
  const last = s.live ? latestStep(node.steps) : undefined
  return {
    name,
    muted,
    subject,
    live: !!s.live,
    failed: s.status === "error",
    tone: row.expandable || s.task || s.kind === "agent" || !s.kind ? "neutral" : s.kind === "model" ? "llm" : "tool",
    meta: formatMs(s.end - s.start),
    tooltip: [s.actor && actorLabel(s.actor), s.worker, name, s.tag, s.hint, s.status === "error" ? "failed" : "", formatMs(s.end - s.start), last && `now: ${stepText(last, last.kind === "llm")}`]
      .filter(Boolean)
      .join(" · "),
  }
}

interface TraceRowProps {
  row: Row
  index: number
  scale: TimeScale
  trackWidth: number
  selected: boolean
  focusable: boolean
  dimmed: boolean
  offPin: boolean
  onToggle: (key: string) => void
  onSelect: (row: Row) => void
  onFocusRow: (key: string) => void
}

const TraceRow = React.memo(function TraceRow({ row, index, scale, trackWidth, selected, focusable, dimmed, offPin, onToggle, onSelect, onFocusRow }: TraceRowProps) {
  const { node, step, depth } = row
  const span = node.span
  const v = viewOf(row)
  const collapsed = row.expandable && !row.expanded
  const segs = React.useMemo(
    () => (collapsed ? segments(node, scale, trackWidth) : null),
    [collapsed, node, scale, trackWidth]
  )
  const startPct = scale.pos(row.start) * 100
  const endPct = Math.max(startPct, scale.pos(row.end) * 100)
  const roomEnd = Math.min(100 + (72 / Math.max(1, trackWidth)) * 100, ...scale.breaks.filter((b) => b.start >= row.end).map((b) => scale.pos(b.start) * 100))
  const roomStart = Math.max(0, ...scale.breaks.filter((b) => b.end <= row.start).map((b) => scale.pos(b.end) * 100))
  const need = ((14 + v.meta.length * 6.4 + (row.slowest ? 60 : 0)) / Math.max(1, trackWidth)) * 100
  const side = roomEnd - endPct >= need || startPct - roomStart < need ? "right" : "left"
  const badge = row.slowest && (
    <span title="Slowest of its siblings" className="slowest-badge shrink-0 rounded-[4px] border px-1 text-[9.5px] leading-[14px] font-semibold tracking-[0.06em] @max-md/trace:size-2 @max-md/trace:overflow-hidden @max-md/trace:rounded-full @max-md/trace:p-0 @max-md/trace:indent-[-99px]">
      SLOWEST
    </span>
  )

  return (
    <div
      role="treeitem"
      aria-level={depth + 1}
      aria-setsize={row.size}
      aria-posinset={row.pos}
      aria-expanded={row.expandable ? row.expanded : undefined}
      aria-selected={selected}
      aria-label={`${v.name}${v.muted ? `, ${v.muted}` : ""}${v.failed ? ", failed" : ""}${v.live ? ", running" : ""}, ${v.meta}${row.hidden ? `, ${row.hidden} hidden` : ""}${row.slowest ? ", slowest" : ""}`}
      tabIndex={focusable ? 0 : -1}
      data-index={index}
      data-selected={selected ? "true" : undefined}
      onClick={() => onSelect(row)}
      onFocus={() => onFocusRow(row.key)}
      title={v.tooltip}
      className={cn(
        "trace-row group/row absolute inset-x-0 top-0 flex h-[var(--row)] cursor-pointer items-center outline-none select-none",
        "focus-visible:ring-ring/60 focus-visible:ring-2 focus-visible:ring-inset",
        dimmed ? "opacity-30" : offPin && "opacity-35",
        "transition-opacity duration-100"
      )}
      style={{ transform: `translateY(${index * 100}%)` }}
    >
      <div
        className="flex h-full w-[var(--gutter)] min-w-0 shrink-0 items-center gap-1.5 pr-3"
        style={{ paddingLeft: `calc(8px + ${depth} * var(--indent))`, ...(span.actor && !step ? actorStyle(span.color) : {}) }}
      >
        {row.expandable ? (
          <span
            aria-hidden="true"
            onClick={(e) => {
              e.stopPropagation()
              onToggle(row.key)
            }}
            className="text-muted-foreground hover:text-foreground hover:bg-foreground/10 -mr-1 flex size-4 shrink-0 items-center justify-center rounded"
          >
            <ChevronRight className={cn("size-3.5 transition-transform duration-150", row.expanded && "rotate-90")} />
          </span>
        ) : (
          <span aria-hidden="true" className="-mr-1 w-4 shrink-0" />
        )}
        <SpanIcon subject={v.subject} size={20} className={cn("trace-tile", span.actor && !step && "trace-tile-actor")} />
        <span className={cn("text-foreground min-w-[4ch] truncate text-[13px] leading-5", depth === 0 && "font-medium", v.failed && "text-destructive")}>{v.name}</span>
        {v.failed && <CircleAlert aria-hidden="true" className="text-destructive size-3.5 shrink-0" />}
        {span.status === "cached" && !step && <Zap aria-hidden="true" className="text-muted-foreground size-3 shrink-0" />}
        {v.muted && <span className="text-muted-foreground @max-md/trace:hidden min-w-0 shrink-[40] truncate text-xs leading-5">{v.muted}</span>}
        {row.hidden > 0 && (
          <span className="text-muted-foreground bg-foreground/[0.07] shrink-0 rounded px-1 text-[10.5px] leading-4 tabular-nums">+{row.hidden}</span>
        )}
        {v.live && <span aria-hidden="true" className="trace-spinner size-3 shrink-0" />}
        {!step && span.worker && (
          <span className="border-border text-muted-foreground @max-md/trace:hidden shrink-0 rounded-[4px] border px-1 font-mono text-[9.5px] leading-[14px]">{span.worker}</span>
        )}
        {!step && span.hint && (
          <span className="text-muted-foreground bg-foreground/[0.06] @max-md/trace:hidden shrink-0 rounded px-1 font-mono text-[9.5px] leading-[14px]">{span.hint}</span>
        )}
        {!step && span.attempt != null && span.attempt > 1 && (
          <span className="border-border text-muted-foreground shrink-0 rounded-[4px] border px-1 font-mono text-[9.5px] leading-[14px] tabular-nums">×{span.attempt}</span>
        )}
      </div>

      <div className="relative mr-[var(--tail)] ml-2.5 h-full flex-1">
        <div
          aria-hidden="true"
          className={cn(
            "trace-bar absolute top-1/2 h-3.5 min-w-[3px] -translate-y-1/2 overflow-hidden rounded-[4px] border",
            `tbar-${v.tone}`,
            v.failed && "tbar-error",
            v.live && "tbar-live"
          )}
          style={{ left: `${startPct}%`, width: `${endPct - startPct}%` }}
        >
          {segs && segs.length > 0 && (
            <span className="absolute inset-x-px inset-y-[3.5px]">
              {segs.map((s, i) => (
                <span key={i} className={cn("absolute inset-y-0 min-w-px rounded-[1px]", `seg-${s.tone}`)} style={{ left: `${s.left}%`, width: `${s.width}%` }} />
              ))}
            </span>
          )}
        </div>
        <span
          className="text-muted-foreground @max-sm/trace:text-[10.5px] pointer-events-none absolute top-1/2 flex -translate-y-1/2 items-center gap-1.5 text-[11.5px] leading-none whitespace-nowrap tabular-nums"
          style={side === "right" ? { left: `calc(${endPct}% + 7px)` } : { right: `calc(${100 - startPct}% + 7px)` }}
        >
          {side === "left" && badge}
          <span className={cn(v.failed && "text-destructive")}>{v.meta}</span>
          {side === "right" && badge}
        </span>
      </div>
    </div>
  )
})

function parallelism(spans: TraceSpan[]) {
  const tasks = spans.filter((s) => s.task)
  const actors = spans.filter((s) => s.actor)
  const units = tasks.length > 0 ? tasks : actors.length > 0 ? actors : spans
  const events: [number, number][] = []
  let running = 0
  for (const u of units) {
    if (u.live) running++
    events.push([u.start, 1], [Math.max(u.start, u.end), -1])
  }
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
    running,
    peak,
    at: (t: number) => units.reduce((n, u) => n + (u.start <= t && t <= Math.max(u.start, u.end) ? 1 : 0), 0),
    path: (scale: TimeScale) => {
      const y = (v: number) => peak - v
      const x = (t: number) => Math.min(1, scale.pos(t)) * 1000
      const d = points.map(([t, v], i) => `${i ? "L" : "M"}${x(t)} ${y(v)}`).join(" ")
      return `${d} L1000 ${y(0)} Z`
    },
  }
}

function traceStats(spans: TraceSpan[]) {
  let tokens = 0
  let llm = 0
  let tool = 0
  let failed = 0
  for (const s of spans) {
    tokens += s.tokens ?? 0
    if (!s.task) {
      if (s.kind === "model") llm++
      else if (s.kind === "tool") tool++
    }
    if (s.status === "error") failed++
    for (const st of s.steps ?? []) {
      tokens += st.tokens ?? 0
      if (st.kind === "llm") llm++
      else if (st.kind === "tool") tool++
      if (st.status === "error") failed++
    }
  }
  return { tokens, llm, tool, failed }
}

function Stat({ label, title, children }: { label: string; title?: string; children: React.ReactNode }) {
  return (
    <div
      title={title}
      className="border-border min-w-0 border-l px-4 py-2.5 first:border-l-0 @max-md/trace:px-3 @max-md/trace:nth-4:border-l-0 @max-md/trace:nth-[n+4]:border-t"
    >
      <div className="text-muted-foreground truncate text-[10.5px] leading-4 font-medium tracking-[0.08em] uppercase">{label}</div>
      <div className="text-foreground mt-1 truncate text-[15px] leading-5 font-medium tabular-nums">{children}</div>
    </div>
  )
}

export function AgentTrace({
  spans,
  duration,
  breaks,
  idleMs = 0,
  tags,
  runId = "run",
  title,
  status,
  errors,
  selectedId,
  focusActor,
  model,
  defaultTime,
  showRuler = true,
  labelWidth,
  rowHeight = 30,
  onSpanSelect,
  onStepSelect,
  className,
  style,
  ref,
  ...rest
}: AgentTraceProps) {
  const rootRef = React.useRef<HTMLDivElement>(null)
  const scrollRef = React.useRef<HTMLDivElement>(null)
  const rulerRef = React.useRef<HTMLDivElement>(null)
  const [cardWidth, setCardWidth] = React.useState(0)
  const [trackWidth, setTrackWidth] = React.useState(600)
  const [sbw, setSbw] = React.useState(0)
  const [view, setView] = React.useState({ top: 0, height: 640 })
  const [dragWidth, setDragWidth] = React.useState<number | null>(null)
  const [selectedOwn, setSelectedOwn] = React.useState<string | null>(null)
  const selected = selectedId !== undefined ? selectedId : selectedOwn
  const [flipped, setFlipped] = React.useState<ReadonlySet<string>>(() => new Set())
  const [focusKey, setFocusKey] = React.useState<string | null>(null)
  const [pin, setPin] = React.useState<number | null>(null)
  const wantFocus = React.useRef(false)

  React.useLayoutEffect(() => {
    const root = rootRef.current
    const ruler = rulerRef.current
    const scroller = scrollRef.current
    if (!root || typeof ResizeObserver === "undefined") return
    const ro = new ResizeObserver(() => {
      setCardWidth(root.clientWidth)
      if (ruler) setTrackWidth(Math.max(80, ruler.clientWidth))
      if (scroller) {
        setSbw(scroller.offsetWidth - scroller.clientWidth)
        setView({ top: scroller.scrollTop, height: scroller.clientHeight })
      }
    })
    ro.observe(root)
    if (ruler) ro.observe(ruler)
    if (scroller) ro.observe(scroller)
    return () => ro.disconnect()
  }, [])

  const narrow = cardWidth > 0 && cardWidth < 560
  const maxGutter = Math.max(260, cardWidth * 0.6)
  const gutter = Math.round(
    narrow ? clamp(cardWidth * 0.5, 150, 250) : clamp(dragWidth ?? labelWidth ?? (cardWidth > 0 ? cardWidth * 0.4 : 320), 260, maxGutter)
  )

  const tree = React.useMemo(() => buildTree(spans), [spans])
  const rows = React.useMemo(() => flatten(tree, flipped), [tree, flipped])
  const total = React.useMemo(() => Math.max(1, duration ?? spans.reduce((max, s) => Math.max(max, s.end), 0)), [spans, duration])
  const scale = React.useMemo(() => timeScale(total, breaks, BREAK_PX / Math.max(200, trackWidth)), [total, breaks, trackWidth])
  const step = niceStep(scale.drawn)
  const ticks = React.useMemo(() => {
    const out: { t: number; pos: number }[] = []
    if (!scale.breaks.some((b) => b.start <= 0)) out.push({ t: 0, pos: 0 })
    const add = (from: number, to: number) => {
      const stop = to < total ? scale.pos(to) : Infinity
      for (let t = Math.max(1, Math.ceil(from / step)) * step; t < to; t += step) {
        const pos = scale.pos(t)
        if ((stop - pos) * trackWidth < 30) break
        if (out.length === 0 || (pos - out[out.length - 1]!.pos) * trackWidth >= 48) out.push({ t, pos })
      }
    }
    let at = 0
    for (const b of scale.breaks) {
      add(at, b.start)
      at = b.end
    }
    add(at, total)
    return out
  }, [scale, total, trackWidth, step])
  const stats = React.useMemo(() => traceStats(spans), [spans])
  const parallel = React.useMemo(() => parallelism(spans), [spans])
  const pinned = pin != null
  const pinTime = clamp(pin ?? defaultTime ?? total, 0, total)
  const nowPct = scale.pos(pinTime) * 100
  const pinCount = React.useMemo(() => (pin == null ? 0 : parallel.at(pin)), [parallel, pin])
  const pinFrom = (clientX: number) => {
    const el = rulerRef.current
    if (!el) return
    const r = el.getBoundingClientRect()
    setPin(scale.time(clamp((clientX - r.left) / Math.max(1, r.width), 0, 1)))
  }
  const pinHandlers = {
    onPointerDown: (e: React.PointerEvent<HTMLElement>) => {
      if (e.button !== 0) return
      e.currentTarget.setPointerCapture(e.pointerId)
      pinFrom(e.clientX)
    },
    onPointerMove: (e: React.PointerEvent<HTMLElement>) => {
      if (e.currentTarget.hasPointerCapture(e.pointerId)) pinFrom(e.clientX)
    },
    onDoubleClick: () => setPin(null),
  }
  const onPinKey = (e: React.KeyboardEvent) => {
    const stepPx = (e.shiftKey ? 40 : 4) / Math.max(1, trackWidth)
    const p = scale.pos(pinTime)
    if (e.key === "ArrowLeft") setPin(scale.time(clamp(p - stepPx, 0, 1)))
    else if (e.key === "ArrowRight") setPin(scale.time(clamp(p + stepPx, 0, 1)))
    else if (e.key === "Home") setPin(0)
    else if (e.key === "End" || e.key === "Escape") setPin(null)
    else return
    e.preventDefault()
  }
  React.useEffect(() => {
    if (!pinned) return
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setPin(null)
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [pinned])
  const runState = status ?? "completed"

  React.useLayoutEffect(() => {
    const el = scrollRef.current
    if (el) setSbw(el.offsetWidth - el.clientWidth)
  }, [rows.length])

  const onSpanSelectRef = React.useRef(onSpanSelect)
  onSpanSelectRef.current = onSpanSelect
  const onStepSelectRef = React.useRef(onStepSelect)
  onStepSelectRef.current = onStepSelect
  const selectRow = React.useCallback((row: Row) => {
    setSelectedOwn(row.key)
    if (row.step) onStepSelectRef.current?.(row.step, row.node.span)
    else onSpanSelectRef.current?.(row.node.span)
  }, [])
  const toggle = React.useCallback(
    (key: string) =>
      setFlipped((cur) => {
        const next = new Set(cur)
        if (!next.delete(key)) next.add(key)
        return next
      }),
    []
  )

  const focusIndex = Math.max(0, rows.findIndex((r) => r.key === focusKey))
  const moveFocus = (i: number) => {
    const idx = clamp(i, 0, rows.length - 1)
    const row = rows[idx]
    if (!row) return
    setFocusKey(row.key)
    wantFocus.current = true
    const el = scrollRef.current
    if (!el) return
    const top = idx * rowHeight
    if (top < el.scrollTop) el.scrollTop = top
    else if (top + rowHeight > el.scrollTop + el.clientHeight) el.scrollTop = top + rowHeight - el.clientHeight
  }
  React.useLayoutEffect(() => {
    if (!wantFocus.current) return
    wantFocus.current = false
    scrollRef.current?.querySelector<HTMLElement>(`[data-index="${focusIndex}"]`)?.focus({ preventScroll: true })
  })

  const onTreeKeyDown = (e: React.KeyboardEvent) => {
    const row = rows[focusIndex]
    if (!row) return
    const page = Math.max(1, Math.floor(view.height / rowHeight) - 1)
    switch (e.key) {
      case "ArrowDown":
        moveFocus(focusIndex + 1)
        break
      case "ArrowUp":
        moveFocus(focusIndex - 1)
        break
      case "PageDown":
        moveFocus(focusIndex + page)
        break
      case "PageUp":
        moveFocus(focusIndex - page)
        break
      case "Home":
        moveFocus(0)
        break
      case "End":
        moveFocus(rows.length - 1)
        break
      case "ArrowRight":
        if (row.expandable && !row.expanded) toggle(row.key)
        else if (rows[focusIndex + 1]?.parentIndex === focusIndex) moveFocus(focusIndex + 1)
        break
      case "ArrowLeft":
        if (row.expanded) toggle(row.key)
        else if (row.parentIndex >= 0) moveFocus(row.parentIndex)
        break
      case "Enter":
      case " ":
        selectRow(row)
        break
      default:
        return
    }
    e.preventDefault()
  }

  const first = Math.max(0, Math.floor(view.top / rowHeight) - OVERSCAN)
  const last = Math.min(rows.length, Math.ceil((view.top + view.height) / rowHeight) + OVERSCAN)
  const shown: number[] = []
  for (let i = first; i < last; i++) shown.push(i)
  if (rows.length > 0 && (focusIndex < first || focusIndex >= last)) shown.push(focusIndex)

  const focusKeyActor = focusActor ? actorKey(focusActor) : null
  const domain = "absolute left-[calc(var(--gutter)+10px)]"
  const breakCols = (label: boolean) =>
    scale.breaks.map((b) => (
      <div
        key={b.start}
        data-slot="trace-break"
        className="idle-break absolute inset-y-0 flex justify-center overflow-hidden border-x border-dashed"
        style={{ left: `${scale.pos(b.start) * 100}%`, width: `${(scale.pos(b.end) - scale.pos(b.start)) * 100}%` }}
      >
        {label && (
          <span className="text-muted-foreground bg-card mt-2 h-fit rotate-180 rounded-sm py-1 text-[10.5px] leading-none font-medium whitespace-nowrap [writing-mode:vertical-rl]">
            {formatIdle(b.end - b.start)}
          </span>
        )}
      </div>
    ))

  return (
    <div
      ref={(node) => {
        rootRef.current = node
        if (typeof ref === "function") ref(node)
        else if (ref) ref.current = node
      }}
      data-slot="agent-trace"
      data-run={runState}
      style={
        {
          "--gutter": `${gutter}px`,
          "--row": `${rowHeight}px`,
          "--tail": narrow ? "56px" : "84px",
          "--indent": narrow ? "10px" : "16px",
          "--sbw": `${sbw}px`,
          ...style,
        } as React.CSSProperties
      }
      className={cn("group/trace @container/trace bg-card text-card-foreground border-border w-full overflow-hidden rounded-xl border shadow-sm", className)}
      {...rest}
    >
      <div data-slot="trace-header" className="border-border flex h-11 items-center gap-2 border-b px-4 @max-md/trace:px-3">
        <Sparkles aria-hidden="true" className="trace-sparkle size-3.5 shrink-0" />
        <span className="text-foreground shrink-0 text-[13px] font-semibold tracking-tight">Trace</span>
        <span className="text-muted-foreground min-w-0 truncate text-[13px]" title={[title ?? runId, model].filter(Boolean).join(" · ")}>
          {title ?? runId}
        </span>
        {tags?.map((tag) => (
          <span key={tag} className="bg-foreground/[0.06] text-muted-foreground @max-md/trace:hidden max-w-[10rem] shrink-0 truncate rounded px-1.5 text-[11px] leading-[18px]">
            {tag}
          </span>
        ))}
        {title && <span className="text-muted-foreground/80 @max-lg/trace:hidden shrink-0 font-mono text-[11px]">{runId}</span>}
        <span data-state={runState} className="status-badge ml-auto flex shrink-0 items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs leading-4 font-medium">
          <span aria-hidden="true" className="status-dot size-1.5 rounded-full" />
          {STATUS_BADGE[runState]}
        </span>
      </div>

      <div data-slot="trace-stats" className="border-border grid grid-cols-6 border-b @max-md/trace:grid-cols-3">
        <Stat label="Duration" title={idleMs > 0 ? `${formatSpan(total)} from start to end, ${formatSpan(idleMs)} of it idle` : undefined}>
          {formatSpan(Math.max(0, total - idleMs))}
          {idleMs > 0 && (
            <span className="text-muted-foreground ml-1.5 text-xs font-normal @max-md/trace:ml-0 @max-md/trace:block @max-md/trace:text-[11px] @max-md/trace:leading-4">
              <span className="@max-md/trace:hidden">· </span>
              {formatIdle(idleMs)}
            </span>
          )}
        </Stat>
        <Stat label="Cost" title="Cost isn't reported: this trace's telemetry carries no cost data">
          <span className="text-muted-foreground">—</span>
        </Stat>
        <Stat label="Tokens" title={`${stats.tokens.toLocaleString("en-US")} tokens`}>
          {formatCount(stats.tokens)}
        </Stat>
        <Stat label="LLM calls">{stats.llm.toLocaleString("en-US")}</Stat>
        <Stat label="Tool calls">{stats.tool.toLocaleString("en-US")}</Stat>
        <Stat label="Errors">
          <span className={cn((errors ?? stats.failed) > 0 && "text-destructive")}>{errors ?? stats.failed}</span>
        </Stat>
      </div>

      <div className="relative">
        <div data-slot="trace-ruler" className={cn("border-border relative flex h-8 items-center border-b", !showRuler && "h-7")}>
          <span className="text-muted-foreground w-[var(--gutter)] shrink-0 pl-3 text-[10.5px] font-medium tracking-[0.08em] uppercase">Span</span>
          <div ref={rulerRef} {...pinHandlers} className={cn(domain, "inset-y-0 right-[calc(var(--tail)+var(--sbw))] cursor-ew-resize touch-none select-none")}>
            {breakCols(false)}
            {showRuler &&
              ticks.map(({ t, pos }) => (
                <span
                  key={t}
                  className="text-muted-foreground absolute top-1/2 -translate-y-1/2 pl-1.5 text-[11px] leading-none whitespace-nowrap tabular-nums"
                  style={{ left: `${pos * 100}%` }}
                >
                  {t === 0 ? (step >= S ? "0s" : "0ms") : formatSpan(t)}
                </span>
              ))}
            {pinned && (
              <span
                className="pin-chip pointer-events-none absolute top-1/2 z-20 -translate-y-1/2 rounded-[4px] px-1.5 text-[10.5px] leading-[18px] font-medium whitespace-nowrap tabular-nums"
                style={nowPct > 70 ? { right: `calc(${100 - nowPct}% + 6px)` } : { left: `calc(${nowPct}% + 6px)` }}
              >
                {formatSpan(pinTime)}
              </span>
            )}
            <span
              role="slider"
              tabIndex={0}
              aria-label="Pin: drag to see what was running at a moment"
              aria-valuemin={0}
              aria-valuemax={Math.round(total)}
              aria-valuenow={Math.round(pinTime)}
              aria-valuetext={`${formatSpan(pinTime)}${pinned ? `, ${pinCount} running` : ""}`}
              onKeyDown={onPinKey}
              className={cn(
                "now-dot focus-visible:ring-ring absolute bottom-0 z-10 translate-y-1/2 cursor-ew-resize rounded-full outline-none focus-visible:ring-2",
                pinned ? "size-[11px]" : "size-[9px]"
              )}
              style={{ left: `calc(${nowPct}% - ${pinned ? 5.5 : 4.5}px)` }}
            />
          </div>
        </div>

        {parallel.peak > 1 && (
          <div data-slot="trace-concurrency" className="border-border relative flex h-6 items-center border-b" title={`At most ${parallel.peak} running at once`}>
            <span className="text-muted-foreground flex w-[var(--gutter)] shrink-0 items-center gap-1.5 pl-3 text-[10.5px] leading-none">
              <span className="font-medium tracking-[0.08em] uppercase">Parallel</span>
              {pinned ? (
                <span className="tabular-nums" aria-live="polite">
                  <span className="live-text font-medium">{pinCount}</span> running at {formatSpan(pinTime)}
                  <button
                    type="button"
                    onClick={() => setPin(null)}
                    className="hover:text-foreground focus-visible:ring-ring/60 ml-1.5 rounded px-1 outline-none focus-visible:ring-2"
                    title="Clear the pin (Esc)"
                  >
                    ×
                  </button>
                </span>
              ) : (
                <span className="tabular-nums">
                  peak <span className="text-foreground/80">{parallel.peak}</span>
                  {parallel.running > 0 && <span className="live-text"> · {parallel.running} now</span>}
                </span>
              )}
            </span>
            <div {...pinHandlers} className={cn(domain, "inset-y-0 right-[calc(var(--tail)+var(--sbw))] cursor-ew-resize touch-none select-none")}>
              {breakCols(false)}
              <span aria-hidden="true" className="now-line absolute inset-y-0 w-px" style={{ left: `${nowPct}%` }} />
              <svg aria-hidden="true" className="absolute inset-x-0 top-1 bottom-0.5 block h-[calc(100%-6px)] w-full" viewBox={`0 0 1000 ${parallel.peak}`} preserveAspectRatio="none">
                <path d={parallel.path(scale)} className="parallel-path" strokeWidth={1} vectorEffect="non-scaling-stroke" />
              </svg>
            </div>
          </div>
        )}

        <div
          ref={scrollRef}
          onScroll={(e) => setView({ top: e.currentTarget.scrollTop, height: e.currentTarget.clientHeight })}
          className="relative max-h-[min(72vh,52rem)] overflow-y-auto overscroll-contain [scrollbar-width:thin]"
        >
          <div className="relative" style={{ height: rows.length * rowHeight + 8 }}>
            <div aria-hidden="true" className={cn(domain, "pointer-events-none inset-y-0 right-[var(--tail)]")}>
              {ticks.map(({ t, pos }) => (
                <span key={t} className="trace-grid absolute inset-y-0 w-px" style={{ left: `${pos * 100}%` }} />
              ))}
              {breakCols(true)}
            </div>
            <span aria-hidden="true" className="bg-border pointer-events-none absolute inset-y-0 w-px" style={{ left: "var(--gutter)" }} />

            <div role="tree" aria-label={`Spans in ${title ?? runId}`} onKeyDown={onTreeKeyDown} className="absolute inset-x-0 top-1" style={{ height: rows.length * rowHeight }}>
              {shown.map((i) => {
                const row = rows[i]!
                const actor = row.node.span.actor
                return (
                  <TraceRow
                    key={row.key}
                    row={row}
                    index={i}
                    scale={scale}
                    trackWidth={trackWidth}
                    selected={selected === row.key}
                    focusable={i === focusIndex}
                    dimmed={focusKeyActor != null && (actor ? actorKey(actor) : "") !== focusKeyActor}
                    offPin={pinned && !(row.start <= pinTime && pinTime <= row.end)}
                    onToggle={toggle}
                    onSelect={selectRow}
                    onFocusRow={setFocusKey}
                  />
                )
              })}
            </div>

            <div aria-hidden="true" className={cn(domain, "pointer-events-none inset-y-0 right-[var(--tail)]")}>
              <span className="now-line absolute inset-y-0 w-px" style={{ left: `${nowPct}%` }} />
            </div>
          </div>
        </div>

        {!narrow && (
          <div
            role="separator"
            aria-orientation="vertical"
            aria-label="Resize span names"
            aria-valuenow={gutter}
            aria-valuemin={260}
            aria-valuemax={Math.round(maxGutter)}
            tabIndex={0}
            onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
            onPointerMove={(e) => {
              if (!e.currentTarget.hasPointerCapture(e.pointerId)) return
              const rect = rootRef.current?.getBoundingClientRect()
              if (rect) setDragWidth(clamp(e.clientX - rect.left, 260, maxGutter))
            }}
            onPointerUp={(e) => {
              if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId)
            }}
            onDoubleClick={() => setDragWidth(null)}
            onKeyDown={(e) => {
              const d = e.key === "ArrowLeft" ? -16 : e.key === "ArrowRight" ? 16 : 0
              if (!d) return
              e.preventDefault()
              setDragWidth(clamp(gutter + d, 260, maxGutter))
            }}
            className="hover:bg-ring/30 focus-visible:bg-ring/50 absolute inset-y-0 z-20 w-1.5 -translate-x-1/2 cursor-col-resize touch-none outline-none select-none"
            style={{ left: "var(--gutter)" }}
          />
        )}
      </div>
    </div>
  )
}

export default AgentTrace
