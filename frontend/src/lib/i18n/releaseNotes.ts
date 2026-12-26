import type { ReleaseNote } from '../services/selfupdate';
import type { Locale } from './types';
import bundled from './releaseNotes.generated.json';

// Older launchers dropped translations when they cached the signed history.
// Match the whole original entry before applying a bundled translation.
function cachedTranslation(note: ReleaseNote, language: Exclude<Locale, 'ru'>) {
  const entry = bundled.find((item) => item.version === note.version);
  if (!entry || entry.summary !== note.summary || entry.changes.length !== note.changes.length) return;
  if (!entry.changes.every((c, i) => c.kind === note.changes[i].kind && c.text === note.changes[i].text)) return;
  return entry.translations[language === 'es' || language === 'de' ? 'en' : language];
}

export function localizedNote(note: ReleaseNote, language: Locale): ReleaseNote {
  if (language === 'ru') return note;
  const tr = note.translations?.[language] ??
    (language === 'es' || language === 'de' ? note.translations?.en : undefined) ??
    cachedTranslation(note, language);
  const changes = tr?.changes;
  if (!tr || !changes || changes.length !== note.changes.length || !!tr.summary !== !!note.summary ||
      changes.some((text) => !text?.trim())) return note;
  return {
    ...note,
    summary: tr.summary,
    changes: note.changes.map(({ kind }, i) => ({ kind, text: changes[i] })),
  };
}

export function localizedBanner(version: string | undefined, summary: string | undefined, history: ReleaseNote[], language: Locale) {
  if (!version || !summary || language === 'ru') return summary;
  const note = history.find((item) => item.version === version);
  if (note) return note.summary === summary ? localizedNote(note, language).summary : summary;
  return bundled.find((item) => item.version === version && item.summary === summary)?.translations[language === 'es' || language === 'de' ? 'en' : language].summary ?? summary;
}
