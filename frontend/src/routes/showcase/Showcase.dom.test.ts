import { screen, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());

import { msg } from '../../lib/i18n';
import { dismissToast, queuedToasts, toasts } from '../../lib/stores/toasts';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import { endUpdateShow, updateShow } from '../../lib/stores/updateShow';
import Showcase from './Showcase.svelte';
import { RETRY_MS } from './ShowcaseNotices.svelte';

const ANSWER = { timeout: RETRY_MS * 4 };

const frame = async () => {
  await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
  await tick();
};

afterEach(() => {
  for (const item of [...get(toasts), ...queuedToasts()]) dismissToast(item.id);
  document.body.replaceChildren();
  vi.restoreAllMocks();
});

describe('the component showcase', () => {
  it('renders every section with no error and no Svelte warning', async () => {
    const warn = vi.spyOn(console, 'warn');
    const error = vi.spyOn(console, 'error');

    renderDom(Showcase);
    await frame();
    await frame();

    expect(screen.getByRole('heading', { level: 1, name: 'Component showcase' })).toBeTruthy();
    const sections = screen.getAllByRole('heading', { level: 2 }).map((heading) => heading.textContent);
    expect(sections).toEqual(['Actions', 'Fields', 'Status', 'Notices', 'Layers', 'Games', 'Screen parts', 'Launcher update']);
    expect(warn).not.toHaveBeenCalled();
    expect(error).not.toHaveBeenCalled();
  });

  it('lets the page make the notice retry fail, keeping focus on Retry, then succeed, moving focus to what replaced it', async () => {
    const { user } = renderDom(Showcase);
    const notice = () => screen.queryByRole('alert');
    const retry = screen.getByRole('button', { name: 'Retry' });

    retry.focus();
    await user.keyboard('{Enter}');
    expect(retry.getAttribute('aria-busy')).toBe('true');
    await waitFor(() => expect(retry.hasAttribute('aria-busy')).toBe(false), ANSWER);

    expect(retry.isConnected).toBe(true);
    expect(document.activeElement).toBe(retry);
    expect(notice()?.textContent).toContain('The list could not be loaded');
    expect(screen.getByText('Attempts: 1')).toBeTruthy();

    await user.click(screen.getByRole('radio', { name: 'Succeeds' }));
    retry.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(retry.isConnected).toBe(false), ANSWER);

    expect(notice()).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Fail the load again' }));
    expect(screen.getByText('Attempts: 2')).toBeTruthy();
  });

  it('raises a toast of each tone, and one with an action', async () => {
    const { user } = renderDom(Showcase);
    const layers = screen.getByRole('region', { name: 'Layers' });

    for (const kind of ['info', 'success', 'warning', 'danger']) {
      await user.click(within(layers).getByRole('button', { name: kind }));
    }
    await user.click(within(layers).getByRole('button', { name: 'With an action' }));

    const raised = [...get(toasts), ...queuedToasts()];
    expect(raised.map((item) => [item.kind, item.message]).sort()).toEqual(
      [
        ['danger', 'A danger toast'],
        ['info', 'A info toast'],
        ['info', 'A toast with an action'],
        ['success', 'A success toast'],
        ['warning', 'A warning toast'],
      ].sort(),
    );
    expect(raised.find((item) => item.action)?.action?.label).toBe('Undo');
  });

  it('opens a dialog and a confirm dialog from the page; a failed confirm stays open with its error', async () => {
    const { user } = renderDom(Showcase);

    const opener = screen.getByRole('button', { name: 'Open a dialog' });
    await user.click(opener);
    expect(screen.getByRole('dialog', { name: 'A dialog' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(opener);

    await user.click(screen.getByRole('button', { name: 'Open a confirm dialog' }));
    const confirm = screen.getByRole('dialog', { name: 'Remove the game?' });
    await user.click(within(confirm).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(within(confirm).getByRole('alert').textContent).toContain('The action failed'), ANSWER);
    expect(screen.getByRole('dialog', { name: 'Remove the game?' })).toBe(confirm);
  });

  it('shows the saves view\'s cloud copy in its states and the save conflict banner\'s words; Sync now stays focused and busy', async () => {
    const { user } = renderDom(Showcase);
    const games = screen.getByRole('region', { name: 'Games' });

    for (const text of [msg('cloudsaves.disabledHint'), msg('cloudsaves.needsAccount'), msg('cloud.no_canonical_id'), msg('cloudsaves.stateNone'), msg('cloud.network'), msg('cloudsaves.conflictTitle')]) {
      expect(within(games).getAllByText(text).length).toBeGreaterThan(0);
    }
    expect(within(games).getAllByText(/Steam Deck/)).toHaveLength(1);

    const sync = within(games).getAllByRole('button', { name: msg('cloudsaves.syncNow') })[1];
    sync.focus();
    await user.keyboard('{Enter}');

    expect(sync.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(sync);
  });

  it('shows the saves view\'s folder and backups in their states; Back up now stays focused and busy', async () => {
    const { user } = renderDom(Showcase);
    const games = screen.getByRole('region', { name: 'Games' });

    for (const text of [msg('saves.folderLoading'), 'C:/Users/me/Saved Games/Hades', msg('ui.savesMultipleCandidates', { title: 'Hades' }), msg('ui.savesPartialUnreadable'), msg('saves.hintsFailed'), msg('saves.broken'), 'The archive ends early', msg('saves.largeWarning'), msg('saves.gameRunning'), msg('saves.empty')]) {
      expect(within(games).getAllByText(text).length, text).toBeGreaterThan(0);
    }

    const create = within(games).getAllByRole('button', { name: msg('saves.createBackup') })[0];
    create.focus();
    await user.keyboard('{Enter}');

    expect(create.getAttribute('aria-busy')).toBe('true');
    expect(create.textContent).toContain(msg('saves.creating'));
    expect(document.activeElement).toBe(create);
  });
});

// The show covers the window while it runs (lib/components/UpdateShow.svelte, mounted by the app, not
// here): each play has to end on its own, and the motion-off play gives the setting back.
// The kit's held rows show the contract they teach (SettingsRow.svelte): a switch that can say why is
// reached by Tab, held, and hears the hint, then the row's reason once.
describe("the showcase's held settings rows", () => {
  it('hold their switches the way the rows of the settings do', async () => {
    const { user } = renderDom(Showcase);
    for (const [id, hint, reason] of [
      ['kit-row-disabled', 'A panel over the running game', 'Not available in the portable build'],
      ['kit-row-disabled-link', 'Saves a video of the game', 'The recorder is not installed'],
    ]) {
      const toggle = within(screen.getByTestId(id)).getByRole('switch');
      expect([tabbable(toggle), toggle.getAttribute('aria-disabled'), description(toggle)], id).toEqual([true, 'true', `${hint} ${reason}`]);
      const checked = toggle.getAttribute('aria-checked');
      await user.click(toggle);
      expect(toggle.getAttribute('aria-checked'), id).toBe(checked);
    }
  });
});

describe('the launcher update plays of the showcase', () => {
  afterEach(() => {
    endUpdateShow();
    document.documentElement.classList.remove('no-anim');
  });

  it('starts the show and, four seconds on, ends applying the way it says', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] });
    const { user } = renderDom(Showcase);
    for (const [name, phase] of [['Update that works', 'finish'], ['Update that fails', 'home']] as const) {
      endUpdateShow();
      await user.click(screen.getByRole('button', { name }));
      expect(get(updateShow)?.phase, name).toBe('run');
      vi.advanceTimersByTime(4000);
      expect(get(updateShow)?.phase, name).toBe(phase);
    }
    endUpdateShow();
    await user.click(screen.getByRole('button', { name: 'Start after an update' }));
    expect(get(updateShow)?.phase).toBe('finish');
  });

  it('plays with motion off and gives the animations setting back when the show is over', async () => {
    const { user } = renderDom(Showcase);
    await user.click(screen.getByRole('button', { name: 'With motion off' }));
    expect(document.documentElement.classList.contains('no-anim')).toBe(true);
    expect(get(updateShow)?.phase).toBe('run');
    endUpdateShow();
    expect(document.documentElement.classList.contains('no-anim')).toBe(false);
  });
});
