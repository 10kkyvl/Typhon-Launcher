import type { Settings as WireSettings } from '../../../bindings/typhon/internal/settings';
import { presentValues } from '../utils/presentValues';
import type { Settings } from './settings';

export function normalizeSettings(s: WireSettings): Settings {
  return {
    ...s,
    downloadSchedule: (s.downloadSchedule ?? []).map((entry) => ({ ...entry, days: entry.days ?? [] })),
    extraLibraryPaths: s.extraLibraryPaths ?? [],
    emulatorPaths: presentValues(s.emulatorPaths ?? {}),
  };
}
