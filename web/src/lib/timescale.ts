/** A long stretch with nothing running, in ms from the start of the run. */
export interface TimeBreak {
  start: number
  end: number
}

/** Maps real time to a position on the axis and back. Work is to scale; each break takes a fixed,
 *  narrow share, however long it lasted. */
export interface TimeScale {
  /** Run length as drawn: working time plus the breaks' drawn widths, in ms. */
  drawn: number
  breaks: TimeBreak[]
  /** Real ms → 0..1 along the axis. */
  pos: (ms: number) => number
  /** 0..1 along the axis → real ms. */
  time: (pos: number) => number
}

/** `breakShare` is the part of the axis one break takes; all of them together never take over 40%. */
export function timeScale(total: number, breaks: TimeBreak[] = [], breakShare = 0.03): TimeScale {
  total = Math.max(1, total)
  const cuts = breaks
    .map((b) => ({ start: Math.max(0, b.start), end: Math.min(total, b.end) }))
    .filter((b) => b.end > b.start)
    .sort((a, b) => a.start - b.start)
  const work = cuts.reduce((n, b) => n - (b.end - b.start), total)
  const share = cuts.length ? Math.min(breakShare, 0.4 / cuts.length) : 0
  if (cuts.length === 0 || work <= 0) {
    return { drawn: total, breaks: [], pos: (ms) => ms / total, time: (p) => p * total }
  }
  const drawn = work / (1 - cuts.length * share)
  // Corner points of the piecewise-linear map: [real ms, drawn ms].
  const pts: [number, number][] = [[0, 0]]
  for (const b of cuts) {
    const [t, d] = pts[pts.length - 1]!
    pts.push([b.start, d + b.start - t], [b.end, d + b.start - t + share * drawn])
  }
  const [t, d] = pts[pts.length - 1]!
  pts.push([total, d + total - t])
  const map = (v: number, from: 0 | 1, to: 0 | 1) => {
    for (let i = 1; i < pts.length; i++) {
      const a = pts[i - 1]!
      const b = pts[i]!
      if (v <= b[from] || i === pts.length - 1) {
        return b[from] > a[from] ? a[to] + ((v - a[from]) / (b[from] - a[from])) * (b[to] - a[to]) : b[to]
      }
    }
    return v
  }
  return { drawn, breaks: cuts, pos: (ms) => map(ms, 0, 1) / drawn, time: (p) => (p >= 1 ? total : map(p * drawn, 1, 0)) }
}

/** Idle time in round figures: 8m, 3h, 16h. */
export const formatIdle = (ms: number) =>
  ms < 5_400_000 ? `${Math.round(ms / 60_000)}m idle` : `${Math.round(ms / 3_600_000)}h idle`
