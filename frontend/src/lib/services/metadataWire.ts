import type { View } from '../../../bindings/typhon/internal/metadata';
import { toCatalogGame } from '../catalog/wire';
import { presentValues } from '../utils/presentValues';
import type { MetadataView } from './metadata';

export function toMetadataView(view: View): MetadataView {
  return {
    ...view,
    game: toCatalogGame(view.game),
    match: view.match || 'idle',
    storeLinks: view.storeLinks && presentValues(view.storeLinks),
    screenshots: (view.screenshots ?? []).flatMap((asset) => {
      const { type } = asset;
      return type ? [{ ...asset, type }] : [];
    }),
  };
}
