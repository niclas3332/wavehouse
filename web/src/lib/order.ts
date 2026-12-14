/** Moves the keys in `moving` as one block to the gap before index `insert`
 * (0..keys.length) of the old list; their order among each other stays. */
export function moveKeys(keys: string[], moving: Set<string>, insert: number): string[] {
  const before = keys.slice(0, insert).filter((k) => !moving.has(k));
  const after = keys.slice(insert).filter((k) => !moving.has(k));
  return [...before, ...keys.filter((k) => moving.has(k)), ...after];
}

/** Keys from index a to b (both included, any order). */
export function range(keys: string[], a: number, b: number): string[] {
  return keys.slice(Math.min(a, b), Math.max(a, b) + 1);
}
