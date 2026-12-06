import { useEffect, useMemo, useState } from "react";
import { AgentTrace, formatSpan, type TraceSpan } from "@/components/ui/agent-trace";
import { formatStepDur, StepList, StepMarks, stepText, stepTotals, type TraceStep } from "@/components/ui/agent-steps";
import { iconFor, SpanIcon } from "@/lib/span-icons";
import { actorKey, actorLabel, actorStyle, assignColors } from "@/lib/actor";
import { formatIdle, timeScale, type TimeScale } from "@/lib/timescale";
import { cn } from "@/lib/utils";
import { api, featureTags, traceState, type TraceDetail, type TraceState, type TraceSummary, type ViewSpan } from "./api";

const POLL_MS = 2000;
const PAGE = 100;
const MAX_TRACES = 1000;

export function App() {
  const [traces, setTraces] = useState<TraceSummary[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(() => hashTrace());
  useEffect(() => {
    if (selectedId && hashTrace() !== selectedId) history.replaceState(null, "", `#${selectedId}`);
  }, [selectedId]);
  useEffect(() => {
    const onHash = () => {
      const id = hashTrace();
      if (id) setSelectedId(id);
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);
  const [detail, setDetail] = useState<TraceDetail | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [pickedId, setPickedId] = useState<string | null>(null);
  const [limit, setLimit] = useState(PAGE);
  const [focusActor, setFocusActor] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    const load = () =>
      api.traces(limit).then(
        (list) => {
          if (cancelled) return;
          setTraces(list);
          setError(null);
          setSelectedId((cur) => cur ?? (list.find((t) => t.running > 0) ?? list[0])?.traceId ?? null);
        },
        (e: Error) => !cancelled && setError(e.message),
      );
    load();
    const timer = setInterval(load, POLL_MS);
    return () => {
      cancelled = true;
      clearInterval(timer);
    };
  }, [limit]);

  const [tick, setTick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => setTick((n) => n + 1), POLL_MS);
    return () => clearInterval(timer);
  }, []);
  useEffect(() => {
    if (!selectedId) return;
    let cancelled = false;
    api.trace(selectedId).then(
      (d) => !cancelled && setDetail(d),
      (e: Error) => !cancelled && setError(e.message),
    );
    return () => {
      cancelled = true;
    };
  }, [selectedId, tick]);

  const pickedStep = useMemo(() => (detail && pickedId ? findStep(detail.spans, pickedId) : null), [detail, pickedId]);
  const picked = detail ? (detail.spans.find((s) => s.id === pickedId) ?? (pickedStep ? null : rootSpan(detail.spans))) : null;
  const colors = useMemo(() => assignColors((detail?.spans ?? []).flatMap((s) => (s.actor ? [s.actor] : []))), [detail]);
  const componentSpans = useMemo(
    () =>
      detail
        ? withHints(detail.spans).map(
            (s): TraceSpan => ({
              ...s,
              color: s.actor ? colors.get(actorKey(s.actor)) : undefined,
              status: s.status === "running" ? "ok" : s.status,
              live: s.status === "running",
              tag: s.workKind && s.workKind !== "feature" ? s.workKind : undefined,
            }),
          )
        : [],
    [detail, colors],
  );
  const openTrace = (traceId: string, spanId?: string) => {
    setSelectedId(traceId);
    setPickedId(spanId ?? null);
    setFocusActor(null);
  };
  const legend = useMemo(() => actorCounts(detail?.spans ?? []), [detail]);
  const sidebar = useMemo(() => [...traces].sort((a, b) => Number(b.running > 0) - Number(a.running > 0)), [traces]);

  return (
    <div className="flex min-h-svh flex-col">
      <header className="border-b px-4 py-3 sm:px-6">
        <h1 className="text-sm font-semibold tracking-tight">agentfall</h1>
      </header>

      <div className="flex flex-1 flex-col md:flex-row">
        <aside className="border-b md:w-72 md:shrink-0 md:border-r md:border-b-0">
          <h2 className="text-muted-foreground px-4 pt-4 pb-2 text-xs font-medium sm:px-6 md:px-4">
            Traces {traces.length > 0 && `(${traces.length})`}
          </h2>
          <ul className="max-h-64 overflow-y-auto pb-2 md:max-h-none">
            {sidebar.map((t) => (
              <li key={t.traceId}>
                <button
                  type="button"
                  onClick={() => {
                    setSelectedId(t.traceId);
                    setPickedId(null);
                    setFocusActor(null);
                  }}
                  aria-current={t.traceId === selectedId}
                  className={cn(
                    "hover:bg-muted focus-visible:ring-ring/50 w-full px-4 py-2 text-left outline-none focus-visible:ring-[3px] sm:px-6 md:px-4",
                    t.traceId === selectedId && "bg-muted",
                  )}
                >
                  <div className="flex items-center gap-2">
                    <span className="truncate text-sm font-medium" title={t.title}>
                      {t.title || t.traceId.slice(0, 8)}
                    </span>
                    <StateChip state={traceState(t.running, t.errors)} running={t.running} errors={t.errors} />
                  </div>
                  <div className="text-muted-foreground mt-0.5 flex items-center gap-2 font-mono text-[11px] tabular-nums">
                    <ActorDots actors={t.actors ?? []} />
                    <span className="truncate">{t.service || "unknown service"}</span>
                    <span className="shrink-0">
                      {t.idleMs ? `${formatSpan(t.durationMs - t.idleMs)} · ${formatIdle(t.idleMs)}` : formatMs(t.durationMs)}
                    </span>
                    {!t.idleMs && <span className="shrink-0">{t.spanCount} spans</span>}
                    <span className="ml-auto shrink-0">{formatAgo(t.start)}</span>
                  </div>
                  {featureTags(t).length > 0 && (
                    <div className="mt-0.5 flex flex-wrap gap-1">
                      {featureTags(t).map((f) => (
                        <span key={f} className="text-muted-foreground max-w-full truncate rounded border px-1.5 text-[11px] leading-4">
                          {f}
                        </span>
                      ))}
                    </div>
                  )}
                  {t.running > 0 && (
                    <div className="text-primary mt-0.5 flex items-center gap-1.5 text-[11px] font-medium">
                      <span aria-hidden="true" className="bg-primary size-1.5 animate-pulse rounded-full motion-reduce:animate-none" />
                      {t.running} {t.running === 1 ? "agent" : "agents"} running now
                    </div>
                  )}
                </button>
              </li>
            ))}
          </ul>
          {traces.length >= limit && limit < MAX_TRACES && (
            <button
              type="button"
              onClick={() => setLimit((n) => Math.min(n + PAGE, MAX_TRACES))}
              className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 mb-2 w-full px-4 py-2 text-left text-xs outline-none focus-visible:ring-[3px] sm:px-6 md:px-4"
            >
              Load more
            </button>
          )}
        </aside>

        <main className="min-w-0 flex-1 p-4 sm:p-6">
          {error && <p className="text-destructive mb-4 text-sm">{error}</p>}
          {detail ? (
            <>
              {legend.length > 0 && (
                <Legend actors={legend} colors={colors} focus={focusActor} onFocus={setFocusActor} />
              )}
              <AgentTrace
                key={detail.traceId}
                spans={componentSpans}
                duration={detail.duration}
                breaks={detail.breaks}
                idleMs={detail.idleMs}
                tags={featureTags(detail)}
                title={detail.title || undefined}
                runId={detail.traceId.slice(0, 8)}
                model={detail.model}
                status={traceState(detail.running, detail.errors)}
                errors={detail.errors}
                selectedId={pickedStep?.step.id ?? picked?.id ?? null}
                focusActor={focusActor}
                defaultTime={detail.duration}
                onSpanSelect={(s) => setPickedId(s.id)}
                onStepSelect={(st) => setPickedId(st.id)}
              />
              {pickedStep && (
                <StepPanel
                  step={pickedStep.step}
                  task={pickedStep.task}
                  color={pickedStep.task.actor ? colors.get(actorKey(pickedStep.task.actor)) : undefined}
                  onOpenSpan={(id) => setPickedId(id)}
                />
              )}
              {picked && (
                <SpanPanel
                  span={picked}
                  scale={timeScale(detail.duration, detail.breaks)}
                  color={picked.actor ? colors.get(actorKey(picked.actor)) : undefined}
                  traceId={detail.traceId}
                  onOpenSpan={(id) => setPickedId(id)}
                  onOpenTrace={openTrace}
                />
              )}
            </>
          ) : (
            traces.length === 0 && !error && <EmptyState />
          )}
        </main>
      </div>
    </div>
  );
}

const STATE_CHIP: Record<TraceState, string> = {
  running: "bg-primary/10 text-primary",
  failed: "bg-destructive/10 text-destructive",
  completed: "",
};

function StateChip({ state, running, errors }: { state: TraceState; running: number; errors: number }) {
  if (state === "completed") return null;
  const text = state === "running" ? `Running${errors > 0 ? ` · ${errors} err` : ""}` : `Failed · ${errors} err`;
  return (
    <span className={cn("shrink-0 rounded px-1.5 text-[11px] font-medium", STATE_CHIP[state])} title={`${running} running, ${errors} errored`}>
      {text}
    </span>
  );
}

function rootSpan(spans: ViewSpan[]): ViewSpan | null {
  const ids = new Set(spans.map((s) => s.id));
  const tops = spans.filter((s) => !s.parentId || !ids.has(s.parentId));
  return [...tops].sort((a, b) => a.start - b.start)[0] ?? spans[0] ?? null;
}

type ActorCount = { key: string; name: string; count: number };

function actorCounts(spans: ViewSpan[]): ActorCount[] {
  const out = new Map<string, ActorCount>();
  for (const s of [...spans].sort((a, b) => a.start - b.start)) {
    if (!s.actor) continue;
    const key = actorKey(s.actor);
    const cur = out.get(key);
    if (cur) cur.count++;
    else out.set(key, { key, name: s.actor, count: 1 });
  }
  return [...out.values()];
}

function Legend({
  actors,
  colors,
  focus,
  onFocus,
}: {
  actors: ActorCount[];
  colors: Map<string, string>;
  focus: string | null;
  onFocus: (a: string | null) => void;
}) {
  const focusKey = focus ? actorKey(focus) : null;
  return (
    <div role="group" aria-label="Who worked on this trace" className="mb-3 flex flex-wrap items-center gap-1.5">
      {actors.map((a) => {
        const on = focusKey === a.key;
        return (
          <button
            key={a.key}
            type="button"
            aria-pressed={on}
            onClick={() => onFocus(on ? null : a.name)}
            className={cn(
              "actor-pill focus-visible:ring-ring/50 inline-flex cursor-pointer items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium outline-none focus-visible:ring-[3px]",
              on && "ring-2 ring-current",
              focusKey && !on && "opacity-40",
            )}
            style={actorStyle(colors.get(a.key))}
          >
            {actorLabel(a.name)}
            <span className="tabular-nums opacity-70">{a.count}</span>
          </button>
        );
      })}
      {focusKey && (
        <button
          type="button"
          onClick={() => onFocus(null)}
          className="text-muted-foreground hover:text-foreground cursor-pointer px-1 text-xs underline-offset-2 hover:underline"
        >
          Show all
        </button>
      )}
    </div>
  );
}

function ActorDots({ actors }: { actors: string[] }) {
  if (actors.length === 0) return null;
  const shown = actors.slice(0, 5);
  const colors = assignColors(actors);
  return (
    <span className="flex shrink-0 -space-x-1" title={actors.map(actorLabel).join(", ")} aria-label={`By ${actors.map(actorLabel).join(", ")}`}>
      {shown.map((a) => (
        <span key={a} className="actor-dot ring-background size-2.5 rounded-full ring-2" style={actorStyle(colors.get(actorKey(a)))} />
      ))}
    </span>
  );
}

const CUT = 24;

function withHints(spans: ViewSpan[]): ViewSpan[] {
  const groups = new Map<string, ViewSpan[]>();
  for (const s of spans) {
    const key = `${s.parentId ?? ""}\u0000${actorKey(s.actor ?? "")}\u0000${(s.title ?? s.label).slice(0, CUT)}`;
    groups.set(key, [...(groups.get(key) ?? []), s]);
  }
  const hints = new Map<string, string>();
  for (const group of groups.values()) {
    if (group.length < 2) continue;
    const suffix = (s: ViewSpan, n: number) => {
      const task = s.attributes?.["task.id"];
      const src = typeof task === "string" && task !== "" ? task : s.id;
      return src.length > n ? `…${src.slice(-n)}` : src;
    };
    for (const n of [4, 6, 8, 12, 16]) {
      const tags = group.map((s) => suffix(s, n));
      if (new Set(tags).size === tags.length || n === 16) {
        group.forEach((s, i) => hints.set(s.id, tags[i]!));
        break;
      }
    }
  }
  return spans.map((s) => (hints.has(s.id) ? { ...s, hint: hints.get(s.id) } : s));
}

function findStep(spans: ViewSpan[], id: string): { step: TraceStep; task: ViewSpan } | null {
  for (const task of spans) {
    const step = task.steps?.find((st) => st.id === id);
    if (step) return { step, task };
  }
  return null;
}

function StepPanel({
  step,
  task,
  color,
  onOpenSpan,
}: {
  step: TraceStep;
  task: ViewSpan;
  color?: string;
  onOpenSpan: (spanId: string) => void;
}) {
  const subject = { kind: step.kind === "llm" ? ("llm" as const) : step.kind === "tool" ? ("tool" as const) : undefined, name: step.name, arg: step.arg };
  return (
    <section aria-label="Step details" className="bg-card text-card-foreground mt-4 rounded-xl border p-4 text-sm shadow-sm">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <SpanIcon subject={subject} size={20} className="trace-tile" />
        <h2 className="min-w-0 font-medium break-words">{stepText(step)}</h2>
        <span className="text-muted-foreground text-xs">{iconFor(subject).label}</span>
      </div>
      <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted-foreground">Task</dt>
        <dd className="flex min-w-0 items-center gap-1.5">
          {task.actor && (
            <span className="actor-pill shrink-0 rounded-full px-1.5 text-[10px] leading-4 font-medium" style={actorStyle(color)}>
              {actorLabel(task.actor)}
            </span>
          )}
          <button type="button" className="text-primary min-w-0 cursor-pointer truncate underline" onClick={() => onOpenSpan(task.id)}>
            {task.title ?? task.label}
          </button>
        </dd>
        <dt className="text-muted-foreground">Status</dt>
        <dd className={cn("font-mono", step.status === "error" && "text-destructive", step.status === "running" && "text-primary")}>
          {step.status === "error" ? "failed" : step.status}
        </dd>
        <dt className="text-muted-foreground">Kind</dt>
        <dd className="font-mono">{step.kind === "llm" ? "model call" : step.kind === "tool" ? "tool call" : step.kind}</dd>
        <dt className="text-muted-foreground">{step.kind === "llm" ? "Model" : "Name"}</dt>
        <dd className="font-mono break-all">{step.name}</dd>
        {step.arg && (
          <>
            <dt className="text-muted-foreground">Input</dt>
            <dd className="font-mono break-all whitespace-pre-wrap">{step.arg}</dd>
          </>
        )}
        <dt className="text-muted-foreground">Started</dt>
        <dd className="font-mono tabular-nums">+{formatStepDur(Math.max(0, step.start - task.start))} into the task</dd>
        <dt className="text-muted-foreground">Duration</dt>
        <dd className="font-mono tabular-nums">
          {formatStepDur(Math.max(0, step.end - step.start))}
          {step.status === "running" && " so far"}
        </dd>
        {step.tokens ? (
          <>
            <dt className="text-muted-foreground">Tokens</dt>
            <dd className="font-mono tabular-nums">{step.tokens.toLocaleString()}</dd>
          </>
        ) : null}
        <dt className="text-muted-foreground">Span id</dt>
        <dd className="font-mono break-all">{step.id}</dd>
      </dl>
    </section>
  );
}

const STATUS_TEXT: Record<string, string> = { ok: "ok", error: "error", cached: "cached", running: "running" };

function SpanPanel({
  span,
  scale,
  color,
  traceId,
  onOpenSpan,
  onOpenTrace,
}: {
  span: ViewSpan;
  scale: TimeScale;
  color?: string;
  traceId: string;
  onOpenSpan: (spanId: string) => void;
  onOpenTrace: (traceId: string, spanId?: string) => void;
}) {
  const attrs = Object.entries(span.attributes ?? {}).sort(([a], [b]) => attrRank(a) - attrRank(b) || a.localeCompare(b));
  const status = span.status ?? "ok";
  return (
    <section
      aria-label="Span details"
      className="bg-card text-card-foreground mt-4 rounded-xl border p-4 text-sm shadow-sm"
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {span.actor && (
          <span className="actor-pill shrink-0 rounded-full px-2 text-xs leading-5 font-medium" style={actorStyle(color)}>
            {actorLabel(span.actor)}
          </span>
        )}
        <h2 className="min-w-0 font-medium break-words">{span.title ?? span.label}</h2>
        {span.hint && <span className="text-muted-foreground font-mono text-xs">{span.hint}</span>}
      </div>
      <dl className="mt-3 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted-foreground">Status</dt>
        <dd className={cn("font-mono break-words", status === "error" && "text-destructive", status === "running" && "text-primary")}>
          {STATUS_TEXT[status] ?? status}
          {span.statusMessage && `: ${span.statusMessage}`}
        </dd>
        {span.startTime && (
          <>
            <dt className="text-muted-foreground">Start</dt>
            <dd className="font-mono tabular-nums">{new Date(span.startTime).toLocaleString()}</dd>
          </>
        )}
        <dt className="text-muted-foreground">Duration</dt>
        <dd className="font-mono tabular-nums">
          {formatSpan(span.end - span.start)}
          {span.running && " so far"}
        </dd>
        {span.workKind && (
          <>
            <dt className="text-muted-foreground">Kind</dt>
            <dd className="font-mono">{span.workKind}</dd>
          </>
        )}
        {span.service && (
          <>
            <dt className="text-muted-foreground">Service</dt>
            <dd className="font-mono break-all">{span.service}</dd>
          </>
        )}
        <dt className="text-muted-foreground">Span id</dt>
        <dd className="font-mono break-all">{span.id}</dd>
        {span.pr?.url && (
          <>
            <dt className="text-muted-foreground">PR</dt>
            <dd>
              <a href={safeURL(span.pr.url)} target="_blank" rel="noreferrer noopener" className="text-primary underline">
                #{span.pr.number}
                {span.pr.state && ` (${span.pr.state.toLowerCase()})`}
                {span.pr.basePr ? ` on #${span.pr.basePr}` : ""}
              </a>
            </dd>
          </>
        )}
      </dl>

      {span.steps && span.steps.length > 0 && <StepsSection span={span} scale={scale} color={color} />}

      {span.links && span.links.length > 0 && (
        <div className="mt-4">
          <h3 className="text-muted-foreground text-xs font-medium">Links</h3>
          <ul className="mt-1 space-y-0.5 font-mono text-xs">
            {span.links.map((l) => {
              const here = l.traceId === traceId;
              const text = here ? `span ${l.spanId}` : `${l.traceId.slice(0, 8)} / ${l.spanId}`;
              return (
                <li key={`${l.traceId}/${l.spanId}`} className="break-all">
                  {l.known ? (
                    <button
                      type="button"
                      className="text-primary cursor-pointer underline"
                      onClick={() => (here ? onOpenSpan(l.spanId) : onOpenTrace(l.traceId, l.spanId))}
                    >
                      {text}
                    </button>
                  ) : (
                    <span className="text-muted-foreground" title="That trace is not in the database">
                      {text}
                    </span>
                  )}
                </li>
              );
            })}
          </ul>
        </div>
      )}

      {attrs.length > 0 && (
        <div className="mt-4">
          <h3 className="text-muted-foreground text-xs font-medium">Attributes ({attrs.length})</h3>
          <table className="mt-1 w-full table-fixed text-left font-mono text-xs">
            <tbody>
              {attrs.map(([k, v]) => (
                <tr key={k} className="border-border/60 border-t align-top">
                  <th scope="row" className="text-muted-foreground w-1/3 py-1 pr-3 font-normal break-all">
                    {k}
                  </th>
                  <td className="py-1 break-all whitespace-pre-wrap">{attrText(v)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}

function StepsSection({ span, scale, color }: { span: ViewSpan; scale: TimeScale; color?: string }) {
  const steps = span.steps ?? [];
  const t = stepTotals(steps);
  const dur = Math.max(1, span.end - span.start);
  return (
    <div className="mt-4">
      <h3 className="text-muted-foreground text-xs font-medium">
        Steps ({steps.length}
        {t.failed > 0 && <span className="text-destructive">, {t.failed} failed</span>})
      </h3>
      <dl className="mt-1 grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-xs">
        <dt className="text-muted-foreground">Tool calls</dt>
        <dd className="font-mono break-words">
          {t.tools.length ? t.tools.map(([name, n]) => `${name} ×${n}`).join(", ") : "none"}
        </dd>
        <dt className="text-muted-foreground">Time</dt>
        <dd className="font-mono tabular-nums">
          model {formatStepDur(t.llmMs)} · tools {formatStepDur(t.toolMs)} · other {formatStepDur(Math.max(0, dur - t.llmMs - t.toolMs))}
        </dd>
        {t.tokens > 0 && (
          <>
            <dt className="text-muted-foreground">Tokens</dt>
            <dd className="font-mono tabular-nums">{t.tokens.toLocaleString()}</dd>
          </>
        )}
      </dl>
      <div className="bg-foreground/10 relative mt-2 h-3 overflow-hidden rounded-full" style={actorStyle(color)} aria-hidden="true">
        <StepMarks steps={steps} from={span.start} to={span.start + dur} scale={scale} />
      </div>
      <div className="text-muted-foreground mt-1 flex gap-3 text-[11px]" style={actorStyle(color)}>
        <span className="flex items-center gap-1"><span className="step-tool size-2 rounded-sm" />tool</span>
        <span className="flex items-center gap-1"><span className="step-llm size-2 rounded-sm" />model</span>
        <span className="flex items-center gap-1"><span className="step-error size-2 rounded-sm" />failed</span>
      </div>
      <StepList steps={steps} from={span.start} live={span.running} className="mt-2" />
    </div>
  );
}

function attrRank(k: string) {
  if (k.startsWith("work.")) return 0;
  if (k.startsWith("task.")) return 1;
  if (k.startsWith("gen_ai.")) return 2;
  return 3;
}

function attrText(v: unknown): string {
  return typeof v === "string" ? v : JSON.stringify(v);
}

function safeURL(u: string): string | undefined {
  try {
    const p = new URL(u);
    return p.protocol === "https:" || p.protocol === "http:" ? p.href : undefined;
  } catch {
    return undefined;
  }
}

function EmptyState() {
  return (
    <div className="text-muted-foreground mx-auto max-w-lg py-16 text-sm">
      <p className="text-foreground font-medium">No traces yet</p>
      <p className="mt-2">
        Point an OpenTelemetry exporter at <code className="text-foreground">http://localhost:4318</code> (OTLP/HTTP,
        protobuf or JSON), or load the sample run:
      </p>
      <pre className="bg-muted text-foreground mt-3 overflow-x-auto rounded-md p-3 text-xs">make seed</pre>
    </div>
  );
}

function hashTrace(): string | null {
  const id = decodeURIComponent(window.location.hash.slice(1));
  return /^[0-9a-f]{32}$/i.test(id) ? id.toLowerCase() : null;
}

function formatMs(ms: number) {
  return ms >= 60_000 ? formatSpan(ms) : ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`;
}

function formatAgo(iso: string) {
  const ms = Date.now() - new Date(iso).getTime();
  if (ms < 60_000) return "just now";
  if (ms < 3_600_000) return `${Math.round(ms / 60_000)}m ago`;
  if (ms < 86_400_000) return `${Math.round(ms / 3_600_000)}h ago`;
  return `${Math.round(ms / 86_400_000)}d ago`;
}
