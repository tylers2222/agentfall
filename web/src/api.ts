import type { TraceSpan } from "@/components/ui/agent-trace";

export type TraceSummary = {
  traceId: string;
  title: string;
  features?: string[];
  service?: string;
  start: string;
  durationMs: number;
  idleMs?: number;
  spanCount: number;
  running: number;
  errors: number;
  actors?: string[];
};

export type PRBadge = { number: number; url?: string; state?: string; basePr?: number };

export type ViewSpan = Omit<TraceSpan, "status"> & {
  status?: TraceSpan["status"] | "running";
  workKind?: string;
  actor?: string;
  title?: string;
  pr?: PRBadge;
  running?: boolean;
  links?: { traceId: string; spanId: string; known: boolean }[];
  startTime?: string;
  statusMessage?: string;
  service?: string;
  attributes?: Record<string, unknown>;
};

export type TraceState = "running" | "failed" | "completed";

export const traceState = (running: number, errors: number): TraceState =>
  running > 0 ? "running" : errors > 0 ? "failed" : "completed";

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

export const featureTags = (t: { title: string; features?: string[] }) =>
  /^Features? /.test(t.title) && t.title.endsWith((t.features ?? []).join(", ")) ? [] : (t.features ?? []);

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path);
  if (!res.ok) throw new Error(`${path}: ${res.status} ${res.statusText}`);
  return res.json() as Promise<T>;
}

export const api = {
  traces: (limit: number) => get<TraceSummary[]>(`/api/traces?limit=${limit}`),
  trace: (id: string) => get<TraceDetail>(`/api/traces/${encodeURIComponent(id)}`),
};
