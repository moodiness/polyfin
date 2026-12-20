// keptAudience leaves out the users or groups a rule names that are no
// longer on the server, once present, their list, is read: the server
// refuses a rule that names them. Until then, the rule keeps them all.
export function keptAudience(
  chosen: readonly string[],
  present: readonly { id: string }[] | undefined,
): string[] {
  if (present === undefined || chosen.length === 0) return [...chosen]
  const ids = new Set(present.map((entry) => entry.id))
  return chosen.filter((id) => ids.has(id))
}
