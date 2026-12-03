// keptAudience leaves out the users or groups a rule names that are no
// longer on the server, once present, their list, is read: the server
// refuses a rule that names them. Until then, the rule keeps them all.
export function keptAudience(
  chosen: readonly string[],
  present: readonly { id: string }[] | undefined,
): string[] {
  if (present === undefined) return [...chosen]
  return chosen.filter((id) => present.some((entry) => entry.id === id))
}
