import { describe, expect, it } from 'vitest';
import { ownersByCatalogGame } from './catalogOwners';

const items = [
  { id: 'c-witcher' },
  { id: 'c-witcher-goty', aliasIds: ['c-witcher', 'c-witcher-ee'] },
  { id: 'c-witcher-ee', aliasIds: ['c-witcher'] },
  { id: 'c-hades', aliasIds: [] },
  { id: 'c-tunic', aliasIds: ['c-tunic-beta', 'c-tunic-beta'] },
  { id: 'c-celeste' },
];

describe('the library game behind each catalog game', () => {
  it('maps the canonical id and every loaded game that names it among its aliases; a later library game wins a shared id', () => {
    const games = [
      { id: 'g-witcher', canonicalGameId: 'c-witcher' },
      { id: 'g-unlinked' },
      { id: 'g-tunic', canonicalGameId: 'c-tunic-beta' },
      { id: 'g-witcher-ee', canonicalGameId: 'c-witcher-ee' },
      { id: 'g-hades', canonicalGameId: 'c-hades' },
      { id: 'g-gone', canonicalGameId: 'c-not-loaded' },
    ];

    expect([...ownersByCatalogGame(games, items)]).toEqual([
      ['c-witcher', 'g-witcher'],
      ['c-witcher-goty', 'g-witcher-ee'],
      ['c-witcher-ee', 'g-witcher-ee'],
      ['c-tunic-beta', 'g-tunic'],
      ['c-tunic', 'g-tunic'],
      ['c-hades', 'g-hades'],
      ['c-not-loaded', 'g-gone'],
    ]);
  });

  it('maps nothing without library games, and only canonical ids without loaded games', () => {
    expect(ownersByCatalogGame([], items).size).toBe(0);
    expect([...ownersByCatalogGame([{ id: 'g-hades', canonicalGameId: 'c-hades' }], [])]).toEqual([['c-hades', 'g-hades']]);
  });
});
