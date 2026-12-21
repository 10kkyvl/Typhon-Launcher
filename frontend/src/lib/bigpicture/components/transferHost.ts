import type { RequestText } from '../contracts';

export type LocalDialog = 'metadata' | 'files' | 'install' | 'confirm';

/** Both transfer prompts use the page's focus scope, on-screen keyboard and pending actions. */
export interface TransferHost {
  readonly dialog: LocalDialog | null;
  readonly dialogElement: HTMLElement | undefined;
  active(): boolean;
  focusDialog(): Promise<void>;
  showDialog(next: LocalDialog, replace?: boolean): Promise<void>;
  closeDialog(): Promise<void>;
  perform(key: string, action: () => Promise<unknown>): Promise<boolean>;
  clearActionPrefix(prefix: string): void;
  requestText: RequestText;
  ongame(id: string): void;
}

export function actionKey(scope: string, id: string, action: string) {
  return `${scope}:${id}:${action}`;
}
