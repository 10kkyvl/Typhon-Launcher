import * as CompatService from '../../../bindings/typhon/internal/compat/service';
import { desktopCall } from './bridge';

export type CompatState = 'unknown' | 'works' | 'broken';

export interface CompatStatus {
  gameId: string;
  state: CompatState;
  attempts: number;
  failures: number;
  bestSeconds: number;
  lastError?: string;
}

// Журнал ведётся локально и не обязан существовать: в браузерном предпросмотре
// и до первого запуска игры он просто пуст.
export function compatStatuses(): Promise<Map<string, CompatStatus>> {
  return desktopCall(
    async () => {
      const list = ((await CompatService.All()) ?? []) as CompatStatus[];
      return new Map(list.map((s) => [s.gameId, s]));
    },
    async () => new Map(),
  );
}
