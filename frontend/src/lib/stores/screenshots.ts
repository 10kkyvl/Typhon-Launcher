import { writable } from 'svelte/store';
import { onScreenshotFailed, onScreenshotSaved, type Saved } from '../services/screenshots';
import { codeText, msg } from '../i18n';
import { actionErrorText } from '../library/errors';
import { toast } from './toasts';

export const lastSavedShot = writable<Saved | null>(null);

// Every call names its action with a literal key, so errors.composed.test.ts reads the pair.
export function screenshotErrorText(err: unknown, action: string): string {
  return actionErrorText(err, action);
}

export function initScreenshots(): () => void {
  const offSaved = onScreenshotSaved((saved) => {
    lastSavedShot.set(saved);
    toast(msg('screenshots.saved', { name: saved.title || saved.name }), 'success');
  });
  const offFailed = onScreenshotFailed((failed) => {
    const reason = codeText(failed.error, '');
    toast(reason ? msg('screenshots.failed', { reason }) : msg('screenshots.failedPlain'), 'danger');
  });
  return () => {
    offSaved();
    offFailed();
  };
}
