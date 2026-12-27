import type { Message } from '../../types';
import type { SearchKey } from '../ru/search';

export const search: Record<SearchKey, Message> = {
  'search.unavailable': 'Búsqueda no disponible',
  'search.releases': { one: '{count} liberación', other: '{count} liberaciones' },
  'search.sources': { one: '{count} fuente', other: '{count} fuentes' },
  'search.placeholder': 'Búsqueda de juegos y lanzamientos',
  'search.games': 'Juegos',
  'search.more': 'y {count} más',
  'search.moreInCatalog': '{count} más en el catálogo',
  'search.releasesNoMatch': 'Resueltos sin partido',
  'search.nothingFound': 'No se encontró nada',
  'search.results': 'Resultados de la búsqueda',
  'search.searching': 'Búsqueda…',
  'search.found': { one: 'Resultado: {count}', other: '{count} resultados' },
};
