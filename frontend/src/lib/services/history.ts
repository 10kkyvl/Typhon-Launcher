import { Service as HistoryService } from '../../../bindings/typhon/internal/history';
import { Kind, type Filter, type Record, type Status } from '../../../bindings/typhon/internal/history';
import { desktopCall, requireDesktop } from './bridge';

export { Kind };
export type { Record, Status };

export interface HistoryFilter {
  kinds?: Kind[];
  query?: string;
  limit?: number;
}

const emptyStatus: Status = { degraded: false, message: '' };

function toFilter(filter: HistoryFilter): Filter {
  return {
    Kinds: filter.kinds && filter.kinds.length > 0 ? filter.kinds : null,
    Query: filter.query ?? '',
    Limit: filter.limit ?? 0,
  };
}

export function listHistory(filter: HistoryFilter = {}): Promise<Record[]> {
  return desktopCall(
    async () => ((await HistoryService.List(toFilter(filter))) ?? []) as unknown as Record[],
    async () => [],
  );
}

export function recentHistory(n: number): Promise<Record[]> {
  return desktopCall(async () => ((await HistoryService.Recent(n)) ?? []) as unknown as Record[], async () => []);
}

export function getHistoryStatus(): Promise<Status> {
  return desktopCall(async () => (await HistoryService.StatusOf()) as unknown as Status, async () => emptyStatus);
}

export async function clearHistory(): Promise<void> {
  requireDesktop();
  await HistoryService.Clear();
}
