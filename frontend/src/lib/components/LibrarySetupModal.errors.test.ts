import { describe, expect, it } from 'vitest';
import source from './LibrarySetupModal.svelte?raw';

describe('LibrarySetupModal error text', () => {
  it('never shows the raw backend error message to the user', () => {
    expect(source).not.toMatch(/err\.message/);
    expect(source).not.toMatch(/instanceof Error/);
  });

  it('keeps every call site fallback distinct and translated', () => {
    expect(source).toContain("failure = actionErrorText(err, msg('modals.librarySetupFolderUnsuitable'));");
    expect(source).toContain("failure = actionErrorText(err, msg('modals.librarySetupFreeSpaceUnknown'));");
    expect(source).toContain("failure = actionErrorText(err, msg('modals.librarySetupCreateFailed'));");
  });
});
