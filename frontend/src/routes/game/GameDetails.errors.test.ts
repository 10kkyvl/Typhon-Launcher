import { describe, expect, it } from 'vitest';
import { gamePageSource as source } from '../../lib/testing/gamePageParts';

describe('GameDetails error toasts', () => {
  it('never shows the raw backend error message to the user', () => {
    expect(source).not.toMatch(/err\.message/);
    expect(source).not.toMatch(/instanceof Error/);
  });

  const sites: Array<{ name: string; snippet: string }> = [
    { name: 'createDesktopShortcut', snippet: "toast(lateErrorText(err, msg('games.shortcutCreateFailedFor', { title })), 'danger');" },
    { name: 'removeDesktopShortcut', snippet: "toast(lateErrorText(err, msg('games.shortcutRemoveFailedFor', { title })), 'danger');" },
    { name: 'refreshMeta', snippet: "toast(metadataErrorText(err, msg('games.detailMetaRefreshError')), 'danger');" },
    { name: 'skipMeta', snippet: "toast(metadataErrorText(err, msg('games.detailMetaSkipError')), 'danger');" },
    { name: 'retryTerminalDownload', snippet: "toast(installErrorText(err, msg('games.detailRetryDownloadError')), 'danger');" },
    { name: 'removeTerminalDownload', snippet: "toast(installErrorText(err, msg('games.detailRemoveDownloadError')), 'danger');" },
    { name: 'discardTerminalDownload', snippet: "toast(installErrorText(err, msg('games.detailDiscardDownloadError')), 'danger');" },
    { name: 'downloadRelease', snippet: "toast(sourceErrorText(err, msg('games.detailPrepareDownloadError')), 'danger');" },
    { name: 'play', snippet: "toast(lateErrorText(err, msg('games.errorPlayFailedFor', { title })), 'danger');" },
    { name: 'addToLibrary', snippet: "toast(lateErrorText(err, msg('games.addToLibraryFailedFor', { title })), 'danger');" },
  ];

  it.each(sites)('$name resolves the error through a translated catalog lookup, not raw text', ({ snippet }) => {
    expect(source).toContain(snippet);
  });
});
