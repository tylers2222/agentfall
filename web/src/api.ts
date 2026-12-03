import type { TraceSpan } from "@/components/ui/agent-trace";

/** Mirrors traceSummary in internal/httpapi/server.go. */
export type TraceSummary = {
  traceId: string;
  title: string;
  features?: string[];
  service?: string;
  start: string;
  durationMs: number;
  /** Part of durationMs when no task ran; set only when that was long. */
  idleMs?: number;
  spanCount: number;
  running: number;
  errors: number;
  /** Who worked on it, by first start (gen_ai.agent.name, else task.role, else service). */
  actors?: string[];
};

export type PRBadge = { number: number; url?: string; state?: string; basePr?: number };

/** A span as the API sends it: the component's TraceSpan plus panel fields. */
export type ViewSpan = Omit<TraceSpan, "status"> & {
  status?: TraceSpan["status"] | "running";
  workKind?: string;
  actor?: string;
  title?: string;
  pr?: PRBadge;
  running?: boolean;
  /** `known`: the linked trace is stored, so it can be opened. */
  links?: { traceId: string; spanId: string; known: boolean }[];
  startTime?: string;
  statusMessage?: string;
  service?: string;
  attributes?: Record<string, unknown>;
};

export type TraceState = "running" | "failed" | "completed";

/** One rule for the header badge and the sidebar chip: Running if any span is
 *  open, else Failed if any span errored, else Completed. */
export const traceState = (running: number, errors: number): TraceState =>
  running > 0 ? "running" : errors > 0 ? "failed" : "completed";

/** Mirrors traceView in internal/httpapi/traceview.go. */
export type TraceDetail = {
  traceId: string;
  runId: string;
  title: string;
  features?: string[];
  model?: string;
  service?: string;
  duration: number;
  idleMs?: number;
  breaks?: { start: number; end: number }[];
  running: number;
  errors: number;
  spans: ViewSpan[];
};

/** Features to show as tags: none when the title is already made of them. */
export const featureTags = (t: { title: string; features?: string[] }) =>
  /^Features? /.test(t.title) && t.title.endsWith((t.features ?? []).join(", ")) ? [] : (t.features ?? []);

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path);
  if (!res.ok) throw new Error(`${path}: ${res.status} ${res.statusText}`);
  return res.json() as Promise<T>;
}

export const api = {
  // The newest `limit` traces. The API also pages with ?before=<X-Next-Cursor>;
  // the UI instead grows the limit, so every loaded row stays live.
  traces: (limit: number) => get<TraceSummary[]>(`/api/traces?limit=${limit}`),
  trace: (id: string) => get<TraceDetail>(`/api/traces/${encodeURIComponent(id)}`),
};
