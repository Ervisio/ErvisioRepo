/**
 * Score of `path` for the typed `query` (lower case, no spaces), or -1 when its letters are not all there in
 * order. A run inside the file name counts most, then a run inside the path, then letters spread around; among
 * equals the shorter path wins. `ErvSp.ts`-style queries find `ErvisioShellPalette.ts`.
 */
export function fuzzyScore(path: string, query: string): number {
  const p = path.toLowerCase();
  const base = p.lastIndexOf("/") + 1;
  const inName = p.indexOf(query, base);
  if (inName >= 0) return 3000 - (inName - base) - path.length / 10 + (inName === base ? 300 : 0) + (p.length - inName === query.length ? 200 : 0);
  const inPath = p.indexOf(query);
  if (inPath >= 0) return 2000 - path.length / 10 + (inPath === 0 || p[inPath - 1] === "/" ? 100 : 0);
  // Letters in order: first in the file name alone, then anywhere.
  for (const [from, bonus] of [[base, 1000], [0, 0]] as const) {
    let at = from;
    let runs = 0;
    let last = -2;
    let ok = true;
    for (const c of query) {
      const i = p.indexOf(c, at);
      if (i < 0) {
        ok = false;
        break;
      }
      if (i !== last + 1) runs++;
      last = i;
      at = i + 1;
    }
    if (ok) return bonus + 900 - runs * 20 - path.length / 10;
  }
  return -1;
}

/** The best `limit` paths for a query, best first. */
export function fuzzyFind(paths: readonly string[], query: string, limit: number): string[] {
  const q = query.toLowerCase().replace(/\s+/g, "");
  if (!q) return paths.slice(0, limit);
  const hits: { path: string; score: number }[] = [];
  for (const path of paths) {
    const score = fuzzyScore(path, q);
    if (score >= 0) hits.push({ path, score });
  }
  return hits.sort((a, b) => b.score - a.score || a.path.localeCompare(b.path)).slice(0, limit).map((h) => h.path);
}
