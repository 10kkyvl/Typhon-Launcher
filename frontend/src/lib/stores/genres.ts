import { get, writable } from 'svelte/store';
import { getCatalogGenres, type CatalogGame } from '../services/sources';

// [] is an answer (including a game absent from the catalog). An absent key is still unknown.
export const libraryGenres = writable<Record<string, string[]>>({});
export const genreFailures = writable<ReadonlyMap<string, unknown>>(new Map());

type Genres = Pick<CatalogGame, 'id' | 'aliasIds' | 'genres'>;
const pending = new Set<string>();
const retryAfter = new Map<string, number>();
const redirects = new Map<string, Set<string>>();
const RETRY_AFTER_MS = 60_000;

function saveAnswers(answers: Map<string, string[]>) {
  if (!answers.size) return;
  libraryGenres.update((current) => ({ ...current, ...Object.fromEntries(answers) }));
  if (!get(genreFailures).size) return;
  const failures = new Map(get(genreFailures));
  for (const id of answers.keys()) {
    failures.delete(id);
    retryAfter.delete(id);
  }
  genreFailures.set(failures);
}

function rememberAlias(id: string, canonical: string) {
  if (id === canonical) return;
  const aliases = redirects.get(canonical) ?? new Set<string>();
  aliases.add(id);
  redirects.set(canonical, aliases);
}

// A metadata event outranks a batch read in flight. Keep only ids the library actually asked for.
export function updateLibraryGenres(game: Genres) {
  const current = get(libraryGenres);
  const failures = get(genreFailures);
  const answers = new Map<string, string[]>();
  for (const id of [game.id, ...(game.aliasIds ?? []), ...(redirects.get(game.id) ?? [])]) {
    if (!pending.has(id) && !failures.has(id) && !Object.hasOwn(current, id)) continue;
    rememberAlias(id, game.id);
    answers.set(id, game.genres ?? []);
  }
  saveAnswers(answers);
}

export function retryLibraryGenres(ids: readonly string[]) {
  const failures = get(genreFailures);
  const retry = ids.filter((id) => failures.has(id));
  for (const id of retry) retryAfter.delete(id);
  return requestLibraryGenres(retry);
}

export async function requestLibraryGenres(ids: readonly string[]): Promise<boolean> {
  const current = get(libraryGenres);
  const now = Date.now();
  const missing = [...new Set(ids)].filter((id) =>
    id && !pending.has(id) && !Object.hasOwn(current, id) && (retryAfter.get(id) ?? 0) <= now,
  );
  if (missing.length === 0) return ids.every((id) => !id || Object.hasOwn(current, id));
  for (const id of missing) pending.add(id);
  try {
    const games = await getCatalogGenres(missing);
    const byId = new Map<string, Genres>();
    for (const game of games) {
      byId.set(game.id, game);
      for (const alias of game.aliasIds ?? []) byId.set(alias, game);
    }
    const latest = get(libraryGenres);
    const answers = new Map<string, string[]>();
    for (const id of missing) {
      if (Object.hasOwn(latest, id)) continue;
      const game = byId.get(id);
      if (game) rememberAlias(id, game.id);
      answers.set(id, game?.genres ?? []);
    }
    saveAnswers(answers);
  } catch (err) {
    const latest = get(libraryGenres);
    const failures = new Map(get(genreFailures));
    for (const id of missing) {
      if (Object.hasOwn(latest, id)) continue;
      failures.set(id, err);
      retryAfter.set(id, Date.now() + RETRY_AFTER_MS);
    }
    genreFailures.set(failures);
  } finally {
    for (const id of missing) pending.delete(id);
  }
  const loaded = get(libraryGenres);
  return ids.every((id) => !id || Object.hasOwn(loaded, id));
}
