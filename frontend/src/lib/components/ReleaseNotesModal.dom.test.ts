import { screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { locale, msg } from '../i18n';
import { acknowledgeReleaseNotes, applyRollback, noRollback, SelfUpdateError } from '../services/selfupdate';
import { releaseNotes, rollbackInfo } from '../stores/selfupdate';
import { toasts } from '../stores/toasts';
import { endUpdateShow, takeOverShow } from '../stores/updateShow';
import { renderDom } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { sentToGo } from '../testing/gameDialogsTesting';
import ReleaseNotesModal from './ReleaseNotesModal.svelte';
import PageHeader from './PageHeader.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/selfupdate', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/selfupdate')>()),
  applyRollback: vi.fn(),
  acknowledgeReleaseNotes: vi.fn(),
}));

const NOTE = { version: '1.5.0', publishedAt: '2026-11-20T12:00:00Z', changes: [{ kind: 'fixed' as const, text: 'fixed a thing' }] };
const OLDER = { version: '1.4.2', publishedAt: '2026-11-10T12:00:00Z', changes: [{ kind: 'added' as const, text: 'a new thing' }] };
const title = () => msg('modals.releaseNotesTitle', { version: '1.5.0' });

afterEach(() => {
  const sent = sentToGo();
  resetBindings();
  endUpdateShow();
  releaseNotes.set({ currentVersion: '', unseen: [], history: [] });
  rollbackInfo.set(noRollback());
  toasts.set([]);
  vi.mocked(applyRollback).mockReset();
  vi.mocked(acknowledgeReleaseNotes).mockReset();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
});

describe('the notes themselves', () => {
  it('switches the signed release summary and changes without losing focus or marking the release read', async () => {
    const note = {
      ...NOTE, summary: 'Обзор', changes: [{kind: 'fixed' as const, text: 'Исправление'}],
      translations: {
        en: { summary: 'Overview', changes: ['A fix'] },
        'pt-BR': { summary: 'Resumo', changes: ['Correção'] },
      },
    };
    const initial = get(locale);
    try {
      locale.set('en');
      releaseNotes.set({ currentVersion: note.version, unseen: [note], history: [note] });
      renderDom(ReleaseNotesModal);
      const region = screen.getByRole('document');
      expect(region.textContent).toContain('Overview');
      expect(region.textContent).toContain('A fix');
      locale.set('pt-BR');
      await tick();
      expect(region.textContent).toContain('Resumo');
      expect(region.textContent).toContain('Correção');
      expect(region.textContent).not.toContain('A fix');
      expect(screen.getByRole('dialog', { name: title() })).toBeTruthy();
      expect(document.activeElement).toBe(region);
      locale.set('ru');
      await tick();
      expect(region.textContent).toContain('Исправление');
      expect(acknowledgeReleaseNotes).not.toHaveBeenCalled();
    } finally {
      locale.set(initial);
    }
  });

  it('are a named region in the Tab order that takes the focus on opening, so the keys scroll them; the rollback never does', () => {
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE, OLDER], history: [NOTE, OLDER] });
    rollbackInfo.set({ available: true, version: '1.4.1', reason: '', reasonCode: '' });
    renderDom(ReleaseNotesModal);
    const dialog = screen.getByRole('dialog', { name: title() });

    const region = within(dialog).getByRole('document', { name: title() });
    expect(region.tabIndex).toBe(0);
    expect(within(region).getByText('fixed a thing')).toBeTruthy();
    expect(within(region).getByText('a new thing')).toBeTruthy();
    expect(document.activeElement).toBe(region);
  });

  it('keep a sane outline: the dialog’s title, then one heading a level below it per version', () => {
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE, OLDER], history: [NOTE, OLDER] });
    renderDom(ReleaseNotesModal);
    const dialog = screen.getByRole('dialog', { name: title() });

    const headings = within(dialog).getAllByRole('heading');
    expect(headings.map((heading) => [heading.tagName, heading.textContent?.trim()])).toEqual([
      ['H3', title()],
      ['H4', msg('ui.versionLabel', { version: '1.5.0' })],
      ['H4', msg('ui.versionLabel', { version: '1.4.2' })],
    ]);
    expect(dialog.querySelectorAll('[title]').length).toBe(0);
  });

  it('go away on "Got it", acknowledged once', async () => {
    vi.mocked(acknowledgeReleaseNotes).mockResolvedValue(undefined);
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE], history: [NOTE] });
    const { user } = renderDom(ReleaseNotesModal);
    const dialog = screen.getByRole('dialog', { name: title() });
    const done = within(dialog).getByRole('button', { name: msg('common.gotIt') });
    done.focus();

    await user.keyboard('{Enter}');
    await user.keyboard('{Enter}');

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(vi.mocked(acknowledgeReleaseNotes)).toHaveBeenCalledTimes(1);
  });
});

describe('the rollback offered beside the notes', () => {
  it('keeps its dialog open with the reason when running work refuses it', async () => {
    vi.mocked(applyRollback).mockRejectedValue(new SelfUpdateError('typhon:selfupdate.work_running: selfupdate: an install is running'));
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE], history: [NOTE] });
    rollbackInfo.set({ available: true, version: '1.4.1', reason: '', reasonCode: '' });
    const { user } = renderDom(ReleaseNotesModal);
    const notes = screen.getByRole('dialog', { name: title() });
    await user.click(within(notes).getByRole('button', { name: msg('ui.rollbackButton', { version: '1.4.1' }) }));
    const dialog = await screen.findByRole('dialog', { name: msg('ui.rollbackConfirmTitle', { version: '1.4.1' }) });

    await user.click(within(dialog).getByRole('button', { name: msg('ui.rollbackButton', { version: '1.4.1' }) }));

    expect(await within(dialog).findByText(msg('state.selfupdateReasonWorkRunning'))).toBeTruthy();
    expect(dialog.isConnected).toBe(true);
    expect(get(toasts)).toEqual([]);
    expect(applyRollback).toHaveBeenCalledOnce();
  });
});

describe('the notes of the version the launcher was updated to', () => {
  it('keeps automatic focus quiet until the keyboard is used and restores it quietly on pointer dismissal', async () => {
    vi.mocked(acknowledgeReleaseNotes).mockResolvedValue(undefined);
    const { user } = renderDom(PageHeader, { title: 'Library' });
    const heading = screen.getByRole('heading', { level: 1 });
    heading.focus();
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE], history: [NOTE] });
    renderDom(ReleaseNotesModal);
    const notes = screen.getByRole('document');
    expect(document.activeElement).toBe(notes);
    expect(notes.classList.contains('quiet-focus')).toBe(true);

    await user.keyboard('{PageDown}');
    expect(notes.classList.contains('quiet-focus')).toBe(false);
    await user.tab();
    expect(document.activeElement).not.toBe(notes);
    await user.tab({ shift: true });
    expect(document.activeElement).toBe(notes);
    expect(notes.classList.contains('quiet-focus')).toBe(false);

    await user.click(screen.getByRole('button', { name: msg('common.gotIt') }));
    expect(document.activeElement).toBe(heading);
    expect(heading.classList.contains('quiet-focus')).toBe(true);
    await user.keyboard('{ArrowDown}');
    expect(heading.classList.contains('quiet-focus')).toBe(false);
  });

  it('open at once when no update show is up', () => {
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE], history: [NOTE] });
    renderDom(ReleaseNotesModal);
    expect(screen.getByRole('dialog', { name: title() })).toBeTruthy();
  });

  it('wait for the update show to end: a dialog under it would take focus behind the curtain', async () => {
    takeOverShow(Date.now() - 10_000, '1.5.0');
    releaseNotes.set({ currentVersion: '1.5.0', unseen: [NOTE], history: [NOTE] });
    renderDom(ReleaseNotesModal);
    expect(screen.queryByRole('dialog', { name: title() })).toBeNull();

    endUpdateShow();
    await tick();
    expect(screen.getByRole('dialog', { name: title() })).toBeTruthy();
  });
});
