import type { Game as WireGame } from '../../../bindings/typhon/internal/catalog';
import type { CatalogGame } from '../services/sources';
import { presentValues } from '../utils/presentValues';

export function toCatalogGame(game: WireGame): CatalogGame {
  return {
    ...game,
    externalIds: game.externalIds && { ...game.externalIds },
    providerLinks: game.providerLinks ? presentValues(game.providerLinks) : undefined,
    aliasIds: game.aliasIds ?? undefined,
    aliases: game.aliases ?? undefined,
    releaseYear: game.releaseYear ?? undefined,
    releaseDate: game.releaseDate ?? undefined,
    rating: game.rating ?? undefined,
    ratingCount: game.ratingCount ?? undefined,
    genres: game.genres ?? undefined,
    themes: game.themes ?? undefined,
    platforms: game.platforms ?? undefined,
    metadataUpdatedAt: game.metadataUpdatedAt ?? undefined,
  };
}
