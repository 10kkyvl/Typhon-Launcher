import type { CatalogGame } from '../../lib/services/sources';

/**
 * Which library game stands for each catalog game: the library game's canonical id, and every loaded
 * catalog game that names that id among its aliases. Where two library games claim one id, the later
 * one in `games` wins. Linear in both lists: the catalog can hold thousands of loaded games.
 */
export function ownersByCatalogGame(
  games: readonly { id: string; canonicalGameId?: string }[],
  items: readonly Pick<CatalogGame, 'id' | 'aliasIds'>[],
): Map<string, string> {
  const named = new Map<string, string[]>();
  for (const item of items) {
    for (const alias of new Set(item.aliasIds ?? [])) {
      const holders = named.get(alias);
      if (holders) holders.push(item.id);
      else named.set(alias, [item.id]);
    }
  }
  const map = new Map<string, string>();
  for (const game of games) {
    if (!game.canonicalGameId) continue;
    map.set(game.canonicalGameId, game.id);
    for (const id of named.get(game.canonicalGameId) ?? []) map.set(id, game.id);
  }
  return map;
}
