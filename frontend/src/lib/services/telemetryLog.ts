import { Service as TelemetryLogService } from '../../../bindings/typhon/internal/telemetrylog';
import type { EntryView as RawEntry } from '../../../bindings/typhon/internal/telemetrylog/models';
import { requireDesktop } from './bridge';

export type SentDataKind = 'diagnostics' | 'usagestats' | 'compat' | 'heartbeat' | '';

export interface SentDataEntry {
  kind: SentDataKind;
  endpoint: string;
  sentAt: string;
  payload: string;
  formatted: boolean;
}

function toEntry(raw: RawEntry): SentDataEntry {
  return {
    kind: raw.Kind as SentDataKind,
    endpoint: raw.Endpoint,
    sentAt: raw.SentAt,
    payload: raw.Payload,
    formatted: raw.Formatted,
  };
}

export async function listSentData(): Promise<SentDataEntry[]> {
  requireDesktop();
  const raw = (await TelemetryLogService.List()) ?? [];
  return raw.map(toEntry);
}
