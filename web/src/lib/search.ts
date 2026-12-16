/** Tells whether a song (its title, artist, album …) contains the search text; an empty search keeps all. */
export function matchesQuery(fields: string[], query: string, lang: string): boolean {
  const q = query.trim().toLocaleLowerCase(lang);
  return !q || fields.join("\n").toLocaleLowerCase(lang).includes(q);
}
