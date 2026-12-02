/**
 * Actor colors. Eight hues spread around the wheel, with no red or orange so
 * red only ever means failure. Light enough for dark mode, and every one
 * takes dark text, so pills read the same in both themes.
 */
export const PALETTE = [
  // In contrast order: a trace's actors take slots from the start, so up to
  // five actors get five clearly different hues.
  "#60a5fa", // blue
  "#facc15", // yellow
  "#f472b6", // pink
  "#4ade80", // green
  "#a78bfa", // violet
  "#22d3ee", // cyan
  "#a3e635", // lime
  "#818cf8", // indigo
] as const;

/** Same actor, regardless of case. */
export const actorKey = (name: string) => name.trim().toLowerCase();

/** Display form: first letter upper-cased ("design" → "Design"). */
export const actorLabel = (name: string) => (name ? name.charAt(0).toUpperCase() + name.slice(1) : name);

/**
 * Colors for the actors of one trace (keyed by actorKey): sorted by name,
 * each takes the next palette slot. Up to 8 actors never share a color within
 * a trace, and the same team (the same set of actors) gets the same colors in
 * every trace. A hashed starting slot was tried and dropped: on a cycle of 8
 * hues it puts near neighbours (blue and indigo) side by side.
 */
export function assignColors(actors: Iterable<string>): Map<string, string> {
  const keys = [...new Set([...actors].map(actorKey))].filter(Boolean).sort();
  return new Map(keys.map((k, i) => [k, PALETTE[i % PALETTE.length]!]));
}

/** Style that sets the color for the .actor-pill / .actor-fill / .actor-dot classes. */
export const actorStyle = (color: string | undefined) => ({ "--actor-c": color ?? "#94a3b8" }) as React.CSSProperties;
