import { render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get, writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../lib/i18n';
import { messages, send, type Message, type MessagePage } from '../lib/services/messaging';
import * as chat from '../lib/stores/messaging';
import { user } from '../lib/testing/dom';
import { description } from '../lib/testing/hints';
import OverlayChat from './OverlayChat.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/backend', () => ({ inWails: false }));
vi.mock('../lib/stores/user', () => ({ currentUser: writable({ id: 'me' }), authState: writable('authenticated') }));
vi.mock('../lib/stores/social', () => ({ needsSocialConsent: writable(false) }));
vi.mock('../lib/stores/presence', () => ({ presenceStatus: writable('online') }));
vi.mock('../lib/services/messaging', async (original) => ({
  ...(await original<typeof import('../lib/services/messaging')>()),
  messages: vi.fn(), send: vi.fn(), typing: vi.fn(async () => {}),
}));

const peer = { id: 'peer', username: 'player', displayName: 'Player', avatarUrl: '' };
const other = { ...peer, id: 'other', username: 'other', displayName: 'Other' };

function sent(clientId: string, text: string): Message {
  return {
    clientId, text, id: 'm1', senderId: 'me', recipientId: peer.id, reactions: [],
    createdAt: new Date().toISOString(), expiresAt: new Date(Date.now() + 86_400_000).toISOString(),
  };
}

const show = () => render(OverlayChat, { props: { active: true, focusTick: 0 } });
const field = () => screen.getByRole('textbox') as HTMLTextAreaElement;
const button = () => screen.getByRole('button', { name: msg('social.chatSend') }) as HTMLButtonElement;

beforeEach(() => {
  chat.activePeer.set(peer);
  chat.chatOpen.set(true);
  chat.chatConnected.set(true);
  chat.chatHistoryError.set('');
  chat.chatErrors.set({});
  chat.canSendByPeer.set({});
  chat.conversations.set([]);
  chat.messagesByPeer.set({});
  chat.nextByPeer.set({});
  chat.failedMessages.set(new Set());
  chat.pendingMessages.set(new Set());
});

afterEach(() => {
  chat.closeChat();
  chat.setPanelVisible(false);
  chat.setDraft(peer.id, '');
  chat.setDraft(other.id, '');
  vi.mocked(send).mockReset();
  vi.mocked(messages).mockReset();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('overlay chat commands', () => {
  it('explains an empty send and keeps the field and button focused through a slow submission', async () => {
    const reply = Promise.withResolvers<Message>();
    vi.mocked(send).mockReturnValueOnce(reply.promise);
    show();
    const keys = user();
    const sendButton = button();
    await keys.type(field(), '   ');
    await keys.click(sendButton);
    expect(send).not.toHaveBeenCalled();
    expect(sendButton.disabled).toBe(false);
    expect(sendButton.getAttribute('aria-disabled')).toBe('true');
    expect(description(sendButton)).toBe(msg('overlay.chatSendEmpty'));
    await keys.type(field(), 'Hi{Enter}');
    expect(field().disabled).toBe(false);
    expect(field().readOnly).toBe(true);
    expect(document.activeElement).toBe(field());
    expect(button().getAttribute('aria-busy')).toBe('true');
    await keys.keyboard('{Enter}');
    await keys.click(button());
    expect(send).toHaveBeenCalledTimes(1);
    const [id, clientId, text] = vi.mocked(send).mock.calls[0];
    expect([id, text]).toEqual([peer.id, 'Hi']);
    reply.resolve(sent(clientId, text));
    await vi.waitFor(() => expect(field().value).toBe(''));
    expect(document.activeElement).toBe(field());
    expect(field().readOnly).toBe(false);
    expect(button().hasAttribute('aria-busy')).toBe(false);
    expect(button().getAttribute('aria-disabled')).toBe('true');
  });

  it('keeps a failed send in its own conversation and retries the same message after a remount', async () => {
    const reply = Promise.withResolvers<Message>();
    vi.mocked(send).mockReturnValueOnce(reply.promise);
    // jsdom may have no persistent storage. Give each peer its own draft.
    const drafts = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => drafts.get(key) ?? null,
      setItem: (key: string, value: string) => void drafts.set(key, value),
      removeItem: (key: string) => void drafts.delete(key),
    });
    const { unmount } = show();
    const keys = user();
    await keys.type(field(), 'Hello{Enter}');
    await unmount();
    show();
    expect(field().readOnly).toBe(true);
    expect(field().value).toBe('Hello');
    await keys.click(button());
    expect(send).toHaveBeenCalledTimes(1);
    chat.activePeer.set(other);
    await tick();
    expect(field().readOnly).toBe(false);
    await keys.type(field(), 'Another draft');
    reply.reject(new Error('offline'));
    await vi.waitFor(() => expect(get(chat.failedMessages).size).toBe(1));
    expect(screen.queryByRole('alert')).toBeNull();
    expect(field().value).toBe('Another draft');
    chat.activePeer.set(peer);
    await tick();
    expect(screen.getByRole('alert')).toBeTruthy();
    const [, clientId, text] = vi.mocked(send).mock.calls[0];
    vi.mocked(send).mockResolvedValueOnce(sent(clientId, text));
    await keys.click(screen.getByRole('button', { name: msg('social.chatRetry') }));
    expect(send).toHaveBeenCalledTimes(2);
    expect(vi.mocked(send).mock.calls[1]).toEqual(vi.mocked(send).mock.calls[0]);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(field().value).toBe('');
    expect(chat.getDraft(other.id)).toBe('Another draft');
  });

  it('holds Earlier while loading, retries a failure and focuses the history on the last page', async () => {
    vi.spyOn(console, 'warn').mockImplementation(() => {});
    chat.nextByPeer.set({ peer: 'cursor' });
    const older = Promise.withResolvers<MessagePage>();
    vi.mocked(messages).mockReturnValueOnce(older.promise).mockResolvedValueOnce({
      next: '', messages: [sent('old-id', 'Earlier message')],
    });
    show();
    const keys = user();
    const earlier = screen.getByRole('button', { name: msg('social.chatEarlier') }) as HTMLButtonElement;
    await keys.click(earlier);
    expect(earlier.disabled).toBe(false);
    expect(earlier.getAttribute('aria-busy')).toBe('true');
    expect(document.activeElement).toBe(earlier);
    await keys.keyboard('{Enter}');
    expect(messages).toHaveBeenCalledTimes(1);
    older.reject(new Error('offline'));
    const retry = await screen.findByRole('button', { name: msg('social.chatRetry') });
    await keys.click(retry);
    await screen.findByText('Earlier message');
    expect(document.activeElement?.classList.contains('messages')).toBe(true);
    expect(vi.mocked(messages).mock.calls).toEqual([[peer.id, 'cursor'], [peer.id, 'cursor']]);
    expect(screen.queryByRole('button', { name: msg('social.chatEarlier') })).toBeNull();
  });
});
