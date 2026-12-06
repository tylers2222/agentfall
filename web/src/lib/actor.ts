export const PALETTE = [
  "#60a5fa",
  "#facc15",
  "#f472b6",
  "#4ade80",
  "#a78bfa",
  "#22d3ee",
  "#a3e635",
  "#818cf8",
] as const;

export const actorKey = (name: string) => name.trim().toLowerCase();

export const actorLabel = (name: string) => (name ? name.charAt(0).toUpperCase() + name.slice(1) : name);

export function assignColors(actors: Iterable<string>): Map<string, string> {
  const keys = [...new Set([...actors].map(actorKey))].filter(Boolean).sort();
  return new Map(keys.map((k, i) => [k, PALETTE[i % PALETTE.length]!]));
}

export const actorStyle = (color: string | undefined) => ({ "--actor-c": color ?? "#94a3b8" }) as React.CSSProperties;
