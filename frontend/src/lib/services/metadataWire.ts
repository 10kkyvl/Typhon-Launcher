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
    // View.screenshots already contains only screenshots, even if the wire type is empty.
    screenshots: (view.screenshots ?? []).map((asset) => ({ ...asset, type: 'screenshot' })),
  };
}
