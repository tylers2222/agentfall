import type { TimeScale } from "@/lib/timescale"
import { cn } from "@/lib/utils"

/** One agent step (a tool call, a model call, a hook) inside a task. Mirrors stepView in
 *  internal/httpapi/steps.go. Times are ms from the start of the run. */
export interface TraceStep {
  id: string
  start: number
  end: number
  kind: "tool" | "llm" | "hook" | "other"
  /** Tool name, model, hook name or span title. */
  name: string
  /** What a tool acted on: the command, a file name, a pattern. */
  arg?: string
  status: "ok" | "error" | "running"
  tokens?: number
}

const FILE_TOOLS = new Set(["Read", "Edit", "MultiEdit", "Write", "NotebookEdit", "NotebookRead"])

/** A step in a few words: "Bash: gh pr checks 42", "Edit sign-in.tsx", "thinking…". */
export function stepText(st: TraceStep, live = false): string {
  switch (st.kind) {
    case "llm":
      return live ? "thinking…" : `model reply (${shortModel(st.name)})`
    case "tool":
      return st.arg ? (FILE_TOOLS.has(st.name) ? `${st.name} ${st.arg}` : `${st.name}: ${st.arg}`) : st.name
    case "hook":
      return `hook ${st.name}`
  }
  return st.name
}

const shortModel = (m: string) => m.replace(/^claude-/, "")

/** The step a running task is on: the one that started last. */
export const latestStep = (steps: TraceStep[]) =>
  steps.reduce<TraceStep | undefined>((a, b) => (!a || b.start >= a.start ? b : a), undefined)

export const stepClass = (st: TraceStep) =>
  st.status === "error" ? "step-error" : st.kind === "tool" ? "step-tool" : st.kind === "llm" ? "step-llm" : "step-other"

const formatDur = (ms: number) =>
  ms < 1000 ? `${Math.round(ms)}ms` : ms < 60_000 ? `${(ms / 1000).toFixed(ms < 10_000 ? 1 : 0)}s` : `${Math.floor(ms / 60_000)}m ${Math.round((ms % 60_000) / 1000)}s`

/** Steps as marks across a bar that runs `from`..`to` on the run's time scale. Needs --actor-c. */
export function StepMarks({ steps, from, to, scale }: { steps: TraceStep[]; from: number; to: number; scale: TimeScale }) {
  const left = scale.pos(from)
  const span = scale.pos(to) - left
  if (span <= 0) return null
  return (
    <>
      {steps.slice(-600).map((st) => (
        <span
          key={st.id}
          aria-hidden="true"
          className={cn("absolute inset-y-0 min-w-[2px]", stepClass(st))}
          style={{ left: `${((scale.pos(st.start) - left) / span) * 100}%`, width: `${(Math.max(0, scale.pos(st.end) - scale.pos(st.start)) / span) * 100}%` }}
        />
      ))}
    </>
  )
}

type StepGroup = { key: string; steps: TraceStep[] }

/** Back-to-back steps of the same tool (or model) collapse into one line. */
function group(steps: TraceStep[]): StepGroup[] {
  const out: StepGroup[] = []
  for (const st of steps) {
    const key = `${st.kind}\u0000${st.name}\u0000${st.status === "error"}`
    const last = out[out.length - 1]
    if (last && last.key === key) last.steps.push(st)
    else out.push({ key, steps: [st] })
  }
  return out
}

/** The compact step list: when, what, how long. */
export function StepList({
  steps,
  from,
  live,
  className,
}: {
  steps: TraceStep[]
  from: number
  live?: boolean
  className?: string
}) {
  const groups = group(steps)
  const last = latestStep(steps)
  return (
    <ol className={cn("max-h-72 space-y-px overflow-y-auto font-mono text-[11px] leading-5", className)}>
      {groups.map((g) => {
        const st = g.steps[0]!
        const dur = g.steps.reduce((n, s) => n + Math.max(0, s.end - s.start), 0)
        const args = [...new Set(g.steps.map((s) => s.arg).filter(Boolean))]
        const text =
          g.steps.length === 1
            ? stepText(st, live && st === last && st.kind === "llm")
            : st.kind === "llm"
              ? `model replies (${shortModel(st.name)}) ×${g.steps.length}`
              : `${st.kind === "hook" ? "hook " : ""}${st.name} ×${g.steps.length}${args.length ? `: ${args.slice(0, 3).join(", ")}${args.length > 3 ? ", …" : ""}` : ""}`
        return (
          <li key={st.id} className="flex items-center gap-2" title={g.steps.map((s) => stepText(s)).join("\n")}>
            <span className="text-muted-foreground w-14 shrink-0 text-right tabular-nums">+{formatDur(Math.max(0, st.start - from))}</span>
            <span aria-hidden="true" className={cn("size-2 shrink-0 rounded-sm", stepClass(st))} />
            <span className={cn("min-w-0 flex-1 truncate", st.status === "error" && "text-destructive")}>
              {text}
              {st.status === "error" && " (failed)"}
            </span>
            <span className="text-muted-foreground shrink-0 tabular-nums">{formatDur(dur)}</span>
          </li>
        )
      })}
    </ol>
  )
}

/** Totals for a task's steps: tool calls by name, tokens, model time vs tool time. */
export function stepTotals(steps: TraceStep[]) {
  const tools = new Map<string, number>()
  let tokens = 0
  let llmMs = 0
  let toolMs = 0
  let failed = 0
  for (const st of steps) {
    tokens += st.tokens ?? 0
    const d = Math.max(0, st.end - st.start)
    if (st.kind === "tool") {
      tools.set(st.name, (tools.get(st.name) ?? 0) + 1)
      toolMs += d
    } else if (st.kind === "llm") llmMs += d
    if (st.status === "error") failed++
  }
  return { tools: [...tools.entries()].sort((a, b) => b[1] - a[1]), tokens, llmMs, toolMs, failed }
}

export { formatDur as formatStepDur }
