export interface PageKeyGame {
  id: string;
  canonicalGameId?: string;
}

// Library order breaks ties when multiple installations refer to the
// same catalog entry or to aliases that have been merged.
export function indexLibrary<T extends PageKeyGame>(games: readonly T[]) {
  const byId = new Map<string, T>();
  const firstByCanonicalId = new Map<string, number>();
  games.forEach((game, index) => {
    byId.set(game.id, game);
    const id = game.canonicalGameId;
    if (id && !firstByCanonicalId.has(id)) firstByCanonicalId.set(id, index);
  });

  function findPage(id: string, aliases?: readonly string[]): T | undefined {
    const direct = byId.get(id);
    if (direct) return direct;
    let first = firstByCanonicalId.get(id) ?? games.length;
    for (const alias of aliases ?? []) {
      first = Math.min(first, firstByCanonicalId.get(alias) ?? games.length);
    }
    return games[first];
  }

  return { games, byId, findPage };
}

// The catalog entry is fetched for a page the library does not hold by id. The key
// must not look at the card found through that entry: it appears only after the
// fetch, and a key that follows it refetches forever.
export function catalogLoadKey(id: string, library: ReturnType<typeof indexLibrary>): string {
  return library.findPage(id) ? '' : id;
}

export interface ReleaseLoadInput {
  id: string;
  canonicalId: string | undefined;
  title: string | undefined;
  sideloaded: boolean;
  external: boolean;
}

export function releaseLoadKey(input: ReleaseLoadInput): string {
  const mode = input.sideloaded ? 'sideloaded' : input.external ? 'external' : 'catalog';
  return `${input.id}|${input.canonicalId ?? ''}|${input.title ?? ''}|${mode}`;
}

export function pageTitle(
  game: { title: string } | undefined,
  viaCatalog: boolean,
  catalogTitle: string | undefined,
): string | undefined {
  return viaCatalog ? catalogTitle : (game?.title ?? catalogTitle);
}

const sameGameRelations = ['edition', 'base', 'original'];

// A release the server matched to another edition lands on a card that names that
// edition, so the page of this one has to look there as well. Remakes and ports
// are other games and stay out.
export function sameGameIds(related: readonly { game: { id: string; relation: string } }[]): string[] {
  return related.filter((item) => sameGameRelations.includes(item.game.relation)).map((item) => item.game.id);
}
