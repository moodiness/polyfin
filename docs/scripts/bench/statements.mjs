/** Rank the work done during one replay. A query ID can exceed Number.MAX_SAFE_INTEGER. */
export function statementProfile(before, after) {
  const previous = new Map(before.map((row) => [row.id, row]))
  const statements = []
  let sqlCalls = 0
  for (const row of after) {
    if (row.id == null) throw new Error('PostgreSQL statement IDs are hidden for this role')
    const old = previous.get(row.id)
    previous.delete(row.id)
    const delta = (key) => {
      const value = Number(row[key]) - Number(old?.[key] ?? 0)
      if (!Number.isFinite(value) || value < 0)
        throw new Error('Invalid PostgreSQL statement counters')
      return value
    }
    const calls = delta('calls')
    if (!calls) continue
    const ms = delta('ms')
    sqlCalls += calls
    statements.push({
      id: row.id,
      calls,
      totalMs: ms,
      meanMs: ms / calls,
      rows: delta('rows'),
      sharedHits: delta('hits'),
      sharedReads: delta('reads'),
      tempBlocksWritten: delta('written'),
    })
  }
  if (previous.size) throw new Error('PostgreSQL statement counters disappeared during the replay')
  if (!sqlCalls)
    throw new Error('No SQL recorded during the replay. Check pg_stat_statements.track')
  statements.sort((a, b) => b.totalMs - a.totalMs)
  return { sqlCalls, statements }
}
