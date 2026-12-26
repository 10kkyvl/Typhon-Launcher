import type { Message } from '../../types';
import type { SearchKey } from '../ru/search';

export const search: Record<SearchKey, Message> = {
  'search.unavailable': 'Suchen nicht verfügbar',
  'search.releases': { one: '{count} Freisetzung', other: '{count} Freisetzungen' },
  'search.sources': { one: 'Quelle: {count}', other: '{count} Quellen' },
  'search.placeholder': 'Spiele und Freigaben durchsuchen',
  'search.games': 'Spiele',
  'search.more': 'und {count} mehr',
  'search.moreInCatalog': '{count} mehr im Katalog',
  'search.releasesNoMatch': 'Veröffentlichungen ohne Übereinstimmung',
  'search.nothingFound': 'Nichts gefunden',
  'search.results': 'Suchergebnisse',
  'search.searching': 'Suchen…',
  'search.found': { one: '{count} Ergebnis', other: '{count} Ergebnisse' },
};
