export type Position = [number, number]
export type RouteRun = { path: Position[]; offset: number }

// Split straight stretches at other routes' vertices so different sampling densities
// still produce the same edges. A crossing alone never shares an edge.
function splitEdges(paths: Position[][]) {
  const points = [...new Map(paths.flat().map((point) => [point.join(), point])).values()]
  const sorted = [0, 1].map((axis) => [...points].sort((a, b) => a[axis] - b[axis]))
  return paths.map((path) => {
    const result = path.slice(0, 1)
    for (let i = 1; i < path.length; i++) {
      const a = path[i - 1], b = path[i]
      const dx = b[0] - a[0], dy = b[1] - a[1]
      if (!dx && !dy) continue
      const axis = Math.abs(dx) > Math.abs(dy) ? 0 : 1
      const candidates = sorted[axis]
      const min = Math.min(a[axis], b[axis]), max = Math.max(a[axis], b[axis])
      let low = 0, high = candidates.length
      while (low < high) {
        const mid = Math.floor((low + high) / 2)
        if (candidates[mid][axis] <= min) low = mid + 1
        else high = mid
      }
      const inside: Position[] = []
      for (let j = low; j < candidates.length && candidates[j][axis] < max; j++) {
        const point = candidates[j]
        const cross = (point[0] - a[0]) * dy - (point[1] - a[1]) * dx
        if (Math.abs(cross) <= (max - min) * 1e-9) inside.push(point)
      }
      if (a[axis] > b[axis]) inside.reverse()
      result.push(...inside, b)
    }
    return result
  })
}

export function routeRuns(paths: Position[][], spacing = 5): RouteRun[][] {
  const groups = new Map<string, Map<number, boolean>>()
  const edges = splitEdges(paths).map((path, index) =>
    path.slice(1).map((end, i) => {
      const start = path[i]
      const forward = start[0] < end[0] || (start[0] === end[0] && start[1] < end[1])
      const key = forward ? `${start};${end}` : `${end};${start}`
      const group = groups.get(key) ?? new Map<number, boolean>()
      if (!group.has(index)) group.set(index, forward)
      groups.set(key, group)
      return { start, end, forward, group }
    }),
  )
  return edges.map((route, index) => {
    const runs: RouteRun[] = []
    for (const { start, end, forward, group } of route) {
      // Use the first traveller's direction across bends, including reverse travel.
      const rank = [...group.keys()].indexOf(index) - (group.size - 1) / 2
      const direction = group.values().next().value === forward ? 1 : -1
      const offset = direction * rank * Math.min(spacing, 16 / Math.max(1, group.size - 1))
      const previous = runs.at(-1)
      if (previous && previous.offset === offset) previous.path.push(end)
      else runs.push({ path: [start, end], offset })
    }
    return runs
  })
}

// Work in display pixels. Skip subpixel bends and limit the join at sharp turns.
export function offsetLine(points: Position[], offset: number): Position[] {
  if (!offset) return points
  const path = [points[0]]
  const normals: Position[] = []
  for (let i = 1; i < points.length; i++) {
    const last = path[path.length - 1]
    const dx = points[i][0] - last[0], dy = points[i][1] - last[1]
    const length = Math.hypot(dx, dy)
    if (!length || (length < 2 && i < points.length - 1)) continue
    normals.push([-dy / length, dx / length])
    path.push(points[i])
  }
  if (!normals.length) return points
  return path.map(([x, y], i) => {
    const before = normals[i - 1] ?? normals[i]
    const after = normals[i] ?? before
    const dot = before[0] * after[0] + before[1] * after[1]
    const scale = offset / Math.max(0.7, 1 + dot)
    return [x + (before[0] + after[0]) * scale, y + (before[1] + after[1]) * scale]
  })
}
