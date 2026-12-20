/** How many items are in one list only. A channel rule can name 10,000 channels. */
export function setDifference(a: readonly string[], b: readonly string[]): number {
  if (a === b) return 0
  const left = new Set(a)
  const right = new Set(b)
  let changes = 0
  for (const key of a) if (!right.has(key)) changes++
  for (const key of b) if (!left.has(key)) changes++
  return changes
}

/** Whether the two selections hold the same values, in any order. */
export function sameSet(a: readonly string[], b: readonly string[]): boolean {
  return a.length === b.length && setDifference(a, b) === 0
}
