/** A sortable, collision-resistant id: time prefix + random suffix. */
export function newId(): string {
  const time = Date.now().toString(36).padStart(9, "0");
  const rand = crypto.getRandomValues(new Uint8Array(8));
  return (
    time +
    Array.from(rand, (b) => b.toString(36).padStart(2, "0"))
      .join("")
      .slice(0, 12)
  );
}
