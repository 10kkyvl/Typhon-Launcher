import { render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { getSourceDetails, queryReleases, type ReleasePage, type Source, type SourceDetails } from '../services/sources';
import { sources } from '../stores/sources';
import { toasts } from '../stores/toasts';
import { user } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { sentToGo } from '../testing/gameDialogsTesting';
import { description, tabbable } from '../testing/hints';
import SourceDetailsModal from './SourceDetailsModal.svelte';

const source = {
  id: 's1',
  name: 'FitGirl',
  type: 'url',
  url: 'https://feed.test/fitgirl.json',
  enabled: true,
  status: 'ready',
  health: 'ok',
  lastUpdatedAt: null,
  lastError: '',
  fingerprint: '',
  feedVersion: 1,
  entries: 3,
} as unknown as Source;

vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  getSourceDetails: vi.fn(),
  queryReleases: vi.fn(),
  getRelease: vi.fn(async () => null),
}));

type Page = ReleasePage;
const page = (total = 0): Page => ({ items: [], total, page: 1, pageSize: 50 });

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (err: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

const details = { source, total: 3, available: 3, removed: 0, new: 0, ignored: 0 } as unknown as SourceDetails;

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  sources.set([source]);
  vi.mocked(getSourceDetails).mockResolvedValue(details);
  vi.mocked(queryReleases).mockResolvedValue(page());
});

afterEach(() => {
  const sent = sentToGo();
  resetBindings();
  toasts.set([]);
  sources.set([]);
  vi.mocked(getSourceDetails).mockReset();
  vi.mocked(queryReleases).mockReset();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
});

async function openDialog() {
  render(SourceDetailsModal, { target: app, props: { open: true, sourceId: 's1' } });
  return screen.findByRole('dialog', { name: 'FitGirl' });
}

describe('SourceDetailsModal: retrying what failed to load', () => {
  it('keeps the failed details and the focus on their busy Retry until the answer', async () => {
    const again = deferred<SourceDetails>();
    vi.mocked(getSourceDetails).mockRejectedValueOnce(new Error('ipc')).mockReturnValueOnce(again.promise);
    const dialog = await openDialog();
    const keys = user();
    const text = await within(dialog).findByText(msg('modals.sourceDetailsLoadFailed'));
    const notice = text.closest('[data-tone="danger"]') as HTMLElement;
    expect(notice).not.toBeNull();
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    retry.focus();

    await keys.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    again.resolve(details);
    await vi.waitFor(() => expect(notice.isConnected).toBe(false));
  });

  it('keeps the failed release list and the focus on its busy Retry until the answer', async () => {
    const again = deferred<Page>();
    vi.mocked(queryReleases).mockRejectedValueOnce(new Error('ipc')).mockReturnValueOnce(again.promise);
    const dialog = await openDialog();
    const keys = user();
    const text = await within(dialog).findByText(msg('modals.sourceDetailsReleasesFailed'));
    const notice = text.closest('[data-tone="danger"]') as HTMLElement;
    expect(notice).not.toBeNull();
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    retry.focus();

    await keys.keyboard('{Enter}');

    expect(retry.getAttribute('aria-busy')).toBe('true');
    expect(notice.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    again.resolve(page());
    await within(dialog).findByText(msg('modals.sourceDetailsNoReleases'));
    expect(notice.isConnected).toBe(false);
  });
});

describe('SourceDetailsModal: where a Retry that worked leaves the focus, and a failure said again', () => {
  const release = { release: { id: 'r1', rawTitle: 'Hades v1.0', size: 1, uploadedAt: '', matchStatus: 'matched', matchConfidence: 1, availability: 'available' }, sourceName: 'FitGirl', gameTitle: 'Hades' } as unknown as ReleasePage['items'][number];

  async function pressRetry(dialog: HTMLElement, words: string) {
    const keys = user();
    const notice = (await within(dialog).findByText(words)).closest('.notice') as HTMLElement;
    const region = notice.querySelector('[role="alert"]') as HTMLElement;
    const before = region.firstElementChild;
    const retry = within(notice).getByRole('button', { name: msg('common.retry') });
    retry.focus();
    await keys.keyboard('{Enter}');
    return { region, before, retry };
  }

  it('the details: to the status filter that follows them', async () => {
    vi.mocked(getSourceDetails).mockRejectedValueOnce(new Error('ipc')).mockResolvedValueOnce(details);
    const dialog = await openDialog();

    await pressRetry(dialog, msg('modals.sourceDetailsLoadFailed'));

    await vi.waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement).toBe(within(dialog).getByRole('combobox', { name: msg('modals.sourceDetailsColStatus') }));
  });

  it('the releases: to the first release it brought', async () => {
    vi.mocked(queryReleases).mockRejectedValueOnce(new Error('ipc')).mockResolvedValueOnce({ ...page(1), items: [release] });
    const dialog = await openDialog();

    await pressRetry(dialog, msg('modals.sourceDetailsReleasesFailed'));

    await vi.waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement).toBe(within(dialog).getByRole('button', { name: /Hades v1\.0/ }));
  });

  it('the details failing again in the same words are said again, the focus kept on Retry', async () => {
    vi.mocked(getSourceDetails).mockRejectedValue(new Error('ipc'));
    const dialog = await openDialog();

    const { region, before, retry } = await pressRetry(dialog, msg('modals.sourceDetailsLoadFailed'));

    await vi.waitFor(() => expect(region.firstElementChild).not.toBe(before));
    expect(region.textContent?.trim()).toBe(msg('modals.sourceDetailsLoadFailed'));
    expect(document.activeElement).toBe(retry);
  });

  it('the releases failing again in the same words are said again, the focus kept on Retry', async () => {
    vi.mocked(queryReleases).mockRejectedValue(new Error('ipc'));
    const dialog = await openDialog();

    const { region, before, retry } = await pressRetry(dialog, msg('modals.sourceDetailsReleasesFailed'));

    await vi.waitFor(() => expect(region.firstElementChild).not.toBe(before));
    expect(region.textContent?.trim()).toBe(msg('modals.sourceDetailsReleasesFailed'));
    expect(document.activeElement).toBe(retry);
  });
});

describe('SourceDetailsModal: closed and opened again while a Retry runs', () => {
  it.each([
    ['details', () => vi.mocked(getSourceDetails), 'modals.sourceDetailsLoadFailed'],
    ['releases', () => vi.mocked(queryReleases), 'modals.sourceDetailsReleasesFailed'],
  ] as const)('opens without the old %s failure: no empty notice with a busy Retry', async (_name, call, words) => {
    const never = new Promise<never>(() => {});
    (call() as ReturnType<typeof vi.fn>).mockRejectedValueOnce(new Error('ipc')).mockReturnValue(never);
    const { rerender } = render(SourceDetailsModal, { target: app, props: { open: true, sourceId: 's1' } });
    const first = await screen.findByRole('dialog', { name: 'FitGirl' });
    const keys = user();
    await keys.click(within((await within(first).findByText(msg(words))).closest('.notice') as HTMLElement).getByRole('button', { name: msg('common.retry') }));

    await rerender({ open: false, sourceId: 's1' });
    await rerender({ open: true, sourceId: 's1' });

    const dialog = await screen.findByRole('dialog', { name: 'FitGirl' });
    expect(dialog.querySelectorAll('.notice').length).toBe(0);
  });
});

describe('SourceDetailsModal: an old Retry answering after the dialog was opened again', () => {
  it.each([
    ['details', () => vi.mocked(getSourceDetails) as unknown as ReturnType<typeof vi.fn>, 'modals.sourceDetailsLoadFailed', () => details as unknown],
    ['releases', () => vi.mocked(queryReleases) as unknown as ReturnType<typeof vi.fn>, 'modals.sourceDetailsReleasesFailed', () => page() as unknown],
  ] as const)('leaves the new %s Retry busy, and a second press sends nothing', async (_name, call, words, value) => {
    const old = deferred<unknown>();
    const never = new Promise<never>(() => {});
    call().mockRejectedValueOnce(new Error('ipc')).mockReturnValueOnce(old.promise).mockRejectedValueOnce(new Error('ipc')).mockReturnValue(never);
    const { rerender } = render(SourceDetailsModal, { target: app, props: { open: true, sourceId: 's1' } });
    const keys = user();
    const retryOf = async () => within((await within(await screen.findByRole('dialog', { name: 'FitGirl' })).findByText(msg(words))).closest('.notice') as HTMLElement).getByRole('button', { name: msg('common.retry') });
    await keys.click(await retryOf());
    await rerender({ open: false, sourceId: 's1' });
    await rerender({ open: true, sourceId: 's1' });
    const retry = await retryOf();
    await keys.click(retry);
    expect(retry.getAttribute('aria-busy')).toBe('true');
    const sent = call().mock.calls.length;

    old.resolve(value());
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(retry.getAttribute('aria-busy')).toBe('true');
    await keys.click(retry);
    expect(call().mock.calls.length).toBe(sent);
  });
});

// The search asks Go once the typing pauses. A dialog closed inside that pause asks nothing after.
describe('SourceDetailsModal: the search after the typing pauses', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  async function typeInSearch() {
    const dialog = await openDialog();
    await vi.waitFor(() => expect(queryReleases).toHaveBeenCalledTimes(1));
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    const keys = user();
    await keys.type(within(dialog).getByRole('textbox', { name: msg('modals.sourceDetailsSearchPlaceholder') }), 'Hades');
    expect(queryReleases).toHaveBeenCalledTimes(1);
    return keys;
  }

  it('asks Go for the typed words once the typing pauses', async () => {
    await typeInSearch();

    await vi.advanceTimersByTimeAsync(1000);

    expect(vi.mocked(queryReleases).mock.calls.map(([query]) => query.search)).toEqual(['', 'Hades']);
  });

  it('asks Go nothing when the dialog closed before the typing paused', async () => {
    const keys = await typeInSearch();

    await keys.keyboard('{Escape}');
    expect(screen.queryByRole('dialog')).toBeNull();
    await vi.advanceTimersByTimeAsync(1000);

    expect(vi.mocked(queryReleases).mock.calls.map(([query]) => query.search)).toEqual(['']);
  });
});

describe('SourceDetailsModal: the rest of the dialog', () => {
  it('says the list is loading with a labelled spinner', async () => {
    const pending = deferred<Page>();
    vi.mocked(queryReleases).mockReturnValueOnce(pending.promise);
    const dialog = await openDialog();

    const statuses = within(dialog).getAllByRole('status').map((status) => status.textContent?.trim());
    expect(statuses).toContain(msg('modals.sourceDetailsLoading'));
    pending.resolve(page());
  });

  it('states the source\'s last error in a danger notice read with the dialog', async () => {
    sources.set([{ ...source, lastError: 'typhon:sources.fetch_failed: 503' } as Source]);
    const dialog = await openDialog();

    const notice = dialog.querySelector('[data-tone="danger"]') as HTMLElement;
    expect(notice).not.toBeNull();
    expect(notice.querySelector('[role="alert"], [role="status"]')).toBeNull();
  });

  it('pages the list with named icon buttons', async () => {
    vi.mocked(queryReleases).mockResolvedValue(page(120));
    const dialog = await openDialog();
    const keys = user();
    const next = await within(dialog).findByRole('button', { name: msg('ui.next') });
    expect(within(dialog).getByRole('button', { name: msg('ui.previous') })).toBeTruthy();
    expect(next.classList.contains('icon-btn')).toBe(true);

    await keys.click(next);

    expect(vi.mocked(queryReleases)).toHaveBeenLastCalledWith(expect.objectContaining({ page: 2 }));
  });

  it('hands the focus to the other pager button when the pressed one reaches an end', async () => {
    vi.mocked(queryReleases).mockResolvedValue(page(120));
    const dialog = await openDialog();
    const keys = user();
    const next = await within(dialog).findByRole('button', { name: msg('ui.next') });
    const previous = within(dialog).getByRole('button', { name: msg('ui.previous') });
    next.focus();

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');

    await vi.waitFor(() => expect(next.getAttribute('aria-disabled')).toBe('true'));
    expect(tabbable(next)).toBe(true);
    expect(description(next)).toBe(msg('ui.pageLast'));
    await vi.waitFor(() => expect(document.activeElement).toBe(previous));

    await keys.keyboard('{Enter}');
    await keys.keyboard('{Enter}');

    await vi.waitFor(() => expect(previous.getAttribute('aria-disabled')).toBe('true'));
    expect(description(previous)).toBe(msg('ui.pageFirst'));
    await vi.waitFor(() => expect(document.activeElement).toBe(next));
    await keys.click(previous);
    expect(vi.mocked(queryReleases)).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1 }));
  });

  it('hands the focus to the failure\'s Retry when the first page fails to load and the pager goes with it', async () => {
    vi.mocked(queryReleases).mockResolvedValueOnce(page(120)).mockResolvedValueOnce(page(120)).mockRejectedValueOnce(new Error('ipc'));
    const dialog = await openDialog();
    const keys = user();
    await keys.click(await within(dialog).findByRole('button', { name: msg('ui.next') }));
    const previous = within(dialog).getByRole('button', { name: msg('ui.previous') });
    await vi.waitFor(() => expect(previous.hasAttribute('aria-disabled')).toBe(false));
    previous.focus();

    await keys.keyboard('{Enter}');

    const notice = (await within(dialog).findByText(msg('modals.sourceDetailsReleasesFailed'))).closest('.notice') as HTMLElement;
    await vi.waitFor(() => expect(previous.isConnected).toBe(false));
    await vi.waitFor(() => expect(document.activeElement).toBe(within(notice).getByRole('button', { name: msg('common.retry') })));
  });

  it('leaves the focus alone when the pager button pressed to its end did not hold it', async () => {
    vi.mocked(queryReleases).mockResolvedValue(page(60));
    const dialog = await openDialog();
    const next = await within(dialog).findByRole('button', { name: msg('ui.next') });
    (document.activeElement as HTMLElement | null)?.blur();
    expect(document.activeElement).toBe(document.body);

    next.click();

    await vi.waitFor(() => expect(next.getAttribute('aria-disabled')).toBe('true'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.activeElement).toBe(document.body);
  });
});
