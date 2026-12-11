import { writable } from 'svelte/store';
import { onScreenshotFailed, onScreenshotSaved, type Saved } from '../services/screenshots';
import { codeText, msg } from '../i18n';
import { actionErrorText } from '../library/errors';
import { toast } from './toasts';

export const lastSavedShot = writable<Saved | null>(null);

export function screenshotErrorText(err: unknown, fallback: string = msg('screenshots.actionError')): string {
  return actionErrorText(err, fallback);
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
