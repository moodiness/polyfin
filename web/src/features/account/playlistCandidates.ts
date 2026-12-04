/**
 * How the preview offers an entry's candidates: a list to pick one from, the song chosen shown
 * alone, or nothing. A lone candidate no song was chosen for (one only possible, of an entry not
 * found) is offered to pick, not hidden.
 */
export type CandidateOffer = 'pick' | 'chosen' | 'none'

export function candidateOffer(entry: {
  itemId: string | null
  candidates: readonly { id: string }[]
}): CandidateOffer {
  if (entry.candidates.length === 0) return 'none'
  const chosen = entry.candidates.some((candidate) => candidate.id === entry.itemId)
  return entry.candidates.length > 1 || !chosen ? 'pick' : 'chosen'
}
