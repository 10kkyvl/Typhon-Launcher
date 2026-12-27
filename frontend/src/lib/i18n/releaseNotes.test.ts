import { describe, expect, it } from 'vitest';
import type { ReleaseNote } from '../services/selfupdate';
import { localizedBanner, localizedNote } from './releaseNotes';
import bundled from './releaseNotes.generated.json';

describe('in-app changelog', () => {
  const note = bundled.find((entry) => entry.version === '2.0.0')! as ReleaseNote;
  const cached = { ...note, translations: undefined };

  it('translates the original 1.x cache after an offline upgrade without changing its source', () => {
    const pt = localizedNote(cached, 'pt-BR');
    for (const lang of ['es', 'de'] as const) {
      expect(localizedNote(cached, lang)).toEqual(localizedNote(cached, 'en'));
      expect(localizedBanner(cached.version, cached.summary, [], lang)).toBe(localizedNote(cached, 'en').summary);
    }
    expect(pt.summary).toContain('interface totalmente renovada');
    expect(pt.changes[0].text).toContain('Português (Brasil)');
    expect(localizedNote(cached, 'en').summary).toContain('complete redesign');
    expect(localizedNote(cached, 'ru')).toBe(cached);
    expect(localizedBanner(cached.version, cached.summary, [], 'pt-BR')).toBe(pt.summary);
    expect(cached.summary).toContain('переработали интерфейс');
  });

  it('preserves unexpected or incomplete notes instead of mixing unrelated releases', () => {
    for (const other of [
      { ...cached, version: '0.0.1' },
      { ...cached, changes: [...cached.changes].reverse() },
      { ...cached, translations: { en: { summary: 'Different', changes: [] } } },
    ]) expect(localizedNote(other, 'en')).toBe(other);
  });
});
