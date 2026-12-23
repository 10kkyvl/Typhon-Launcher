import type { Message } from '../../types';
import type { SearchKey } from '../ru/search';

export const search: Record<SearchKey, Message> = {
  'search.unavailable': 'Pesquisa não disponível',
  'search.releases': { one: '{count} versão', other: '{count} versões' },
  'search.sources': { one: '{count} fonte', other: '{count} fontes' },
  'search.placeholder': 'Pesquisar jogos e versões',
  'search.games': 'Jogos',
  'search.more': 'e mais {count}',
  'search.moreInCatalog': 'mais {count} no catálogo',
  'search.releasesNoMatch': 'Versões sem correspondência',
  'search.nothingFound': 'Não foi encontrado nada',
  'search.results': 'Resultados da pesquisa',
  'search.searching': 'Pesquisando…',
  'search.found': { one: '{count} resultado', other: '{count} resultados' },
};
