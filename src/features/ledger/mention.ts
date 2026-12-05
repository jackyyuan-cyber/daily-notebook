// "@东京" in the one-line entry's note: which trip the record goes to.

export interface Mention {
  /** What follows the @, lowercased for matching. */
  query: string;
  /** The note with the @token taken out. */
  rest: string;
}

/** The @token being typed at the end of the note, if any. */
export function mentionIn(note: string): Mention | null {
  const m = /(^|\s)@([^\s@]*)$/.exec(note);
  if (!m) return null;
  return { query: m[2]!.toLowerCase(), rest: note.slice(0, m.index + m[1]!.length).trimEnd() };
}

/** Trips whose name contains the query, names starting with it first. */
export function matchTrips<T extends { name: string }>(trips: T[], query: string): T[] {
  const q = query.trim().toLowerCase();
  if (!q) return trips;
  const hits = trips.filter((t) => t.name.toLowerCase().includes(q));
  return hits.sort((a, b) => Number(!a.name.toLowerCase().startsWith(q)) - Number(!b.name.toLowerCase().startsWith(q)));
}
