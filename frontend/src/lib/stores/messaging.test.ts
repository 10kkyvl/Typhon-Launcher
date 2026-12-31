import { beforeEach, describe, expect, it, vi } from 'vitest';
import { get, writable } from 'svelte/store';
import { msg } from '../i18n';

const handlers = new Map<string, (event: { data: unknown }) => void>();
const api: Record<string, any> = {
  conversations: vi.fn(async () => []),
  messages: vi.fn(async () => ({ messages: [], next: '', canSend: true })),
  notify: vi.fn(async () => false),
  read: vi.fn(async () => {}),
  send: vi.fn(),
  edit: vi.fn(),
  react: vi.fn(async () => {}),
  unreact: vi.fn(async () => {}),
  start: vi.fn(async () => {}),
  stop: vi.fn(async () => {}),
  typing: vi.fn(async () => {}),
};

vi.mock('@wailsio/runtime', () => ({
  Events: { On: vi.fn((name: string, handler: (event: { data: unknown }) => void) => {
    handlers.set(name, handler);
    return vi.fn();
  }) },
}));
vi.mock('../services/backend', () => ({ inWails: true }));
vi.mock('../services/messaging', () => ({
  HISTORY_DAYS: 7,
  isMessageAlive: (message: { createdAt: string; expiresAt: string }, now = Date.now()) => {
    const created = Date.parse(message.createdAt);
    const expires = Date.parse(message.expiresAt);
    return (Number.isNaN(expires) || expires > now) && (Number.isNaN(created) || created >= now - 7 * 24 * 60 * 60 * 1000);
  },
  normalizeMessage: (message: unknown) => {
    const value = message as { reactions?: Array<{ emoji: string; userIds?: string[] | null }> | null };
    return { ...(message as object), reactions: (value.reactions ?? []).map((reaction) => ({ ...reaction, userIds: reaction.userIds ?? [] })) };
  },
  conversations: api.conversations,
  messages: api.messages,
  notify: api.notify,
  read: api.read,
  send: api.send,
  edit: api.edit,
  react: api.react,
  unreact: api.unreact,
  start: api.start,
  stop: api.stop,
  typing: api.typing,
}));
vi.mock('./social', () => ({ needsSocialConsent: writable(false) }));
vi.mock('./presence', () => ({ presenceStatus: writable('online') }));
vi.mock('./user', () => ({ authState: writable('unauthenticated'), currentUser: writable(null) }));

const peer = { id: 'peer-1', username: 'friend', displayName: 'Friend', avatarUrl: '' };

function message(patch: Record<string, unknown> = {}) {
  return {
    id: 'message-1',
    clientId: 'client-1',
    senderId: 'peer-1',
    recipientId: 'me',
    text: 'hello',
    createdAt: new Date().toISOString(),
    expiresAt: new Date(Date.now() + 86400000).toISOString(),
    reactions: [],
    ...patch,
  };
}

async function flush(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

async function load() {
  vi.resetModules();
  handlers.clear();
  for (const mock of Object.values(api)) mock.mockReset();
  api.conversations.mockResolvedValue([{ peer, lastMessage: null, unread: 0, canSend: true }]);
  api.messages.mockResolvedValue({ messages: [], next: '', canSend: true });
  api.start.mockResolvedValue(undefined);
  api.stop.mockResolvedValue(undefined);
  api.read.mockResolvedValue(undefined);
  api.notify.mockResolvedValue(false);
  const user = await import('./user');
  const messaging = await import('./messaging');
  user.currentUser.set({ id: 'me' } as never);
  user.authState.set('authenticated');
  messaging.initMessaging();
  await flush();
  return { user, messaging };
}

async function emit(name: string, data: unknown): Promise<void> {
  await handlers.get(name)?.({ data });
  await flush();
}

beforeEach(() => {
  vi.useRealTimers();
  const drafts = new Map<string, string>();
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: {
    getItem: (key: string) => drafts.get(key) ?? null,
    setItem: (key: string, value: string) => { drafts.set(key, value); },
    removeItem: (key: string) => { drafts.delete(key); },
  } });
  Object.defineProperty(globalThis, 'document', {
    configurable: true,
    value: { visibilityState: 'visible', hasFocus: () => true, documentElement: { lang: '' } },
  });
});

describe('messaging store session and event races', () => {
  it('keeps a replacement toast for its own five seconds', async () => {
    vi.useFakeTimers();
    const { messaging } = await load();
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: message() });
    await vi.advanceTimersByTimeAsync(4000);
    expect(get(messaging.chatToast)?.message.id).toBe('message-1');
    await emit('chat:event', {
      ownerId: 'me', kind: 'message', peerId: peer.id,
      message: message({ id: 'message-2', clientId: 'client-2' }),
    });
    await vi.advanceTimersByTimeAsync(4999);
    expect(get(messaging.chatToast)?.message.id).toBe('message-2');
    await vi.advanceTimersByTimeAsync(1);
    expect(get(messaging.chatToast)).toBeNull();
  });

  it('ignores a stale notify result after logout', async () => {
    const { user, messaging } = await load();
    messaging.conversations.set([{ peer, lastMessage: null, unread: 0, canSend: true }]);
    let resolveNotify!: (shown: boolean) => void;
    api.notify.mockReturnValueOnce(new Promise<boolean>((resolve) => { resolveNotify = resolve; }));

    const pending = emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: message() });
    await flush();
    user.currentUser.set(null);
    user.authState.set('unauthenticated');
    await flush();
    resolveNotify(false);
    await pending;

    expect(get(messaging.chatToast)).toBeNull();
    expect(get(messaging.conversations)).toEqual([]);
  });

  it('does not clear unread before Read succeeds and keeps it after rejection', async () => {
    const { messaging } = await load();
    api.messages.mockResolvedValue({ messages: [message()], next: '', canSend: true });
    let rejectRead!: (error: Error) => void;
    api.read.mockReturnValueOnce(new Promise<void>((_, reject) => { rejectRead = reject; }));
    messaging.conversations.set([{ peer, lastMessage: null, unread: 2, canSend: true }]);

    messaging.openChat(peer);
    await flush();
    expect(api.read).toHaveBeenCalledTimes(1);
    expect(get(messaging.conversations)[0].unread).toBe(2);
    rejectRead(new Error('offline'));
    await flush();
    expect(api.read).toHaveBeenCalledWith(peer.id, 'message-1');
    expect(get(messaging.conversations)[0].unread).toBe(2);
    await messaging.markPeerRead(peer.id);
    expect(get(messaging.conversations)[0].unread).toBe(0);
  });

  it('does not fetch history or conversations again for receipts in a read dialog', async () => {
    const { messaging } = await load();
    api.messages.mockResolvedValue({ messages: [message()], next: '', canSend: true });
    messaging.openChat(peer);
    await flush();
    expect(api.read).toHaveBeenCalledWith(peer.id, 'message-1');
    const calls = api.conversations.mock.calls.length;
    for (let i = 0; i < 3; i++) await emit('chat:event', { ownerId: 'me', kind: 'read', peerId: peer.id });
    expect(api.messages).toHaveBeenCalledTimes(1);
    expect(api.conversations).toHaveBeenCalledTimes(calls);
    expect(get(messaging.chatHistoryError)).toBe('');
  });

  it('refreshes the unread count from a second session without touching the history', async () => {
    const { messaging } = await load();
    messaging.openChat(peer);
    await flush();
    messaging.setPanelVisible(false);
    const conversation = { peer, lastMessage: message(), unread: 3, canSend: true };
    messaging.conversations.set([conversation]);
    api.conversations.mockResolvedValueOnce([{ ...conversation, unread: 1 }]);
    await emit('chat:event', { ownerId: 'me', kind: 'read', peerId: peer.id });
    expect(get(messaging.conversations)[0].unread).toBe(1);
    expect(api.messages).toHaveBeenCalledTimes(1);
    expect(api.read).not.toHaveBeenCalled();
  });

  it('shares a receipt across focus, panel and history changes, including while the call is pending', async () => {
    const { messaging } = await load();
    let finish!: () => void;
    api.read.mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
    api.messages.mockResolvedValue({ messages: [message()], next: '', canSend: true });
    messaging.openChat(peer);
    await flush();
    messaging.setPanelVisible(true);
    await flush();
    expect(api.read).toHaveBeenCalledTimes(1);
    finish();
    await flush();
    messaging.closeChat();
    messaging.openChat(peer);
    await flush();
    expect(api.read).toHaveBeenCalledTimes(1);
    const next = message({ id: 'message-2', clientId: 'client-2', createdAt: new Date(Date.now() + 10).toISOString() });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: next });
    expect(api.read.mock.calls).toEqual([[peer.id, 'message-1'], [peer.id, 'message-2']]);
  });

  it('ignores a late receipt for an older message when the latest call failed', async () => {
    const { messaging } = await load();
    let finish!: () => void;
    api.read.mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; })).mockRejectedValueOnce(new Error('offline'));
    api.messages.mockResolvedValue({ messages: [message()], next: '', canSend: true });
    messaging.conversations.set([{ peer, lastMessage: message(), unread: 1, canSend: true }]);
    messaging.openChat(peer);
    await flush();
    const next = message({ id: 'message-2', clientId: 'client-2', createdAt: new Date(Date.now() + 10).toISOString() });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: next });
    finish();
    await flush();
    expect(get(messaging.conversations)[0].unread).toBe(1);
    await messaging.markPeerRead(peer.id);
    expect(api.read.mock.calls).toEqual([[peer.id, 'message-1'], [peer.id, 'message-2'], [peer.id, 'message-2']]);
    expect(get(messaging.conversations)[0].unread).toBe(0);
  });

  it('does not post a receipt for a message another session has already read', async () => {
    const { messaging } = await load();
    const lastMessage = message();
    messaging.conversations.set([{ peer, lastMessage, unread: 1, canSend: true }]);
    api.conversations.mockResolvedValueOnce([{ peer, lastMessage, unread: 0, canSend: true }]);
    await emit('chat:event', { ownerId: 'me', kind: 'read', peerId: peer.id });
    api.messages.mockResolvedValue({ messages: [lastMessage], next: '', canSend: true });
    messaging.openChat(peer);
    await flush();
    expect(get(messaging.conversations)[0].unread).toBe(0);
    expect(api.read).not.toHaveBeenCalled();
  });

  it('deduplicates incoming events and increments unread once', async () => {
    const { messaging } = await load();
    const incoming = message({ id: 'incoming-1', clientId: 'incoming-client' });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: incoming });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: incoming });

    expect(get(messaging.conversations)[0].unread).toBe(1);
    expect(api.notify).toHaveBeenCalledTimes(1);
  });

  it('merges the own message from SSE without notifying', async () => {
    const { messaging } = await load();
    const own = message({ senderId: 'me', recipientId: peer.id, id: 'own-1', clientId: 'own-client' });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: own });

    expect(get(messaging.messagesByPeer)[peer.id]).toEqual([own]);
    expect(api.notify).not.toHaveBeenCalled();
  });

  it('keeps an own SSE echo when the chat was closed before it arrived', async () => {
    const { messaging } = await load();
    messaging.conversations.set([]);
    messaging.openChat(peer);
    await flush();
    messaging.closeChat();

    const own = message({ senderId: 'me', recipientId: peer.id, id: 'own-closed-1', clientId: 'own-closed-client' });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: own });

    expect(get(messaging.conversations)).toEqual([{ peer, lastMessage: own, unread: 0, canSend: true }]);
    expect(get(messaging.messagesByPeer)[peer.id]).toEqual([own]);
  });

  it('sends a valid clientId and reuses it after a failure on WebKit without randomUUID', async () => {
    const { messaging } = await load();
    const clientId = 'ffffffff-ffff-4fff-bfff-ffffffffffff';
    const sent = message({ senderId: 'me', recipientId: peer.id, clientId });
    api.send.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(sent);
    const fill = vi.fn((bytes: Uint8Array) => bytes.fill(255));
    vi.stubGlobal('crypto', { getRandomValues: fill });
    try {
      await expect(messaging.sendMessage(peer.id, 'hello')).rejects.toThrow('network');
      await messaging.retryMessage(peer.id, clientId);
      expect(fill).toHaveBeenCalledTimes(1);
      expect(api.send).toHaveBeenNthCalledWith(1, peer.id, clientId, 'hello', []);
      expect(api.send).toHaveBeenNthCalledWith(2, peer.id, clientId, 'hello', []);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('retries a failed send with the same clientId', async () => {
    const { messaging } = await load();
    const sent = message({ senderId: 'me', recipientId: peer.id, id: 'sent-1', clientId: 'same-client' });
    api.send.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(sent);

    await expect(messaging.sendMessage(peer.id, 'hello', 'same-client')).rejects.toThrow('network');
    await messaging.retryMessage(peer.id, 'same-client');

    expect(api.send).toHaveBeenNthCalledWith(1, peer.id, 'same-client', 'hello', []);
    expect(api.send).toHaveBeenNthCalledWith(2, peer.id, 'same-client', 'hello', []);
    expect(get(messaging.failedMessages).has('same-client')).toBe(false);
  });

  it('adds a conversation immediately after the first message is sent', async () => {
    const { messaging } = await load();
    messaging.conversations.set([]);
    const sent = message({ senderId: 'me', recipientId: peer.id, id: 'sent-1', clientId: 'first-client' });
    api.send.mockResolvedValueOnce(sent);

    messaging.openChat(peer);
    await flush();
    await messaging.sendMessage(peer.id, 'hello', 'first-client');

    expect(get(messaging.conversations)).toEqual([{ peer, lastMessage: sent, unread: 0, canSend: true }]);
  });

  it('keeps the first conversation when sending finishes after switching chats', async () => {
    const { messaging } = await load();
    const secondPeer = { ...peer, id: 'peer-2', username: 'other', displayName: 'Other' };
    messaging.conversations.set([]);
    let resolveSend!: (value: unknown) => void;
    api.send.mockReturnValueOnce(new Promise((resolve) => { resolveSend = resolve; }));
    const sent = message({ senderId: 'me', recipientId: peer.id, id: 'sent-after-switch', clientId: 'switch-client' });

    messaging.openChat(peer);
    await flush();
    const pending = messaging.sendMessage(peer.id, 'hello', 'switch-client');
    messaging.openChat(secondPeer);
    resolveSend(sent);
    await pending;

    expect(get(messaging.conversations).find((item) => item.peer.id === peer.id)?.lastMessage).toEqual(sent);
  });

  it('keeps a retried conversation when retry finishes after closing the panel', async () => {
    const { messaging } = await load();
    messaging.conversations.set([]);
    const sent = message({ senderId: 'me', recipientId: peer.id, id: 'sent-after-retry', clientId: 'retry-switch-client' });
    api.send.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(sent);

    messaging.openChat(peer);
    await flush();
    await expect(messaging.sendMessage(peer.id, 'hello', 'retry-switch-client')).rejects.toThrow('network');
    messaging.closeChat();
    await messaging.retryMessage(peer.id, 'retry-switch-client');

    expect(get(messaging.conversations).find((item) => item.peer.id === peer.id)?.lastMessage).toEqual(sent);
  });

  it('keeps history loading while switching chats until the active chat finishes', async () => {
    const { messaging } = await load();
    const secondPeer = { ...peer, id: 'peer-2', username: 'other', displayName: 'Other' };
    messaging.conversations.set([
      { peer, lastMessage: null, unread: 0, canSend: true },
      { peer: secondPeer, lastMessage: null, unread: 0, canSend: true },
    ]);
    const resolveHistory: Record<string, (page: unknown) => void> = {};
    api.messages.mockImplementation((peerId: string) => new Promise((resolve) => {
      resolveHistory[peerId] = resolve;
    }));

    messaging.openChat(peer);
    messaging.openChat(secondPeer);
    await flush();
    resolveHistory[peer.id]({ messages: [], next: '', canSend: true });
    await flush();

    expect(get(messaging.activePeer)?.id).toBe(secondPeer.id);
    expect(get(messaging.chatLoading)).toBe(true);
    resolveHistory[secondPeer.id]({ messages: [], next: '', canSend: true });
    await flush();
    expect(get(messaging.chatLoading)).toBe(false);
  });

  it('does not show an old chat error after switching to another chat', async () => {
    const { messaging } = await load();
    const secondPeer = { ...peer, id: 'peer-2', username: 'other', displayName: 'Other' };
    messaging.conversations.set([
      { peer, lastMessage: null, unread: 0, canSend: true },
      { peer: secondPeer, lastMessage: null, unread: 0, canSend: true },
    ]);
    let rejectFirst!: (error: Error) => void;
    const resolveSecond = vi.fn();
    api.messages
      .mockReturnValueOnce(new Promise((_, reject) => { rejectFirst = reject; }))
      .mockReturnValueOnce(new Promise((resolve) => { resolveSecond.mockImplementation(resolve); }));

    messaging.openChat(peer);
    messaging.openChat(secondPeer);
    rejectFirst(new Error('offline'));
    await flush();

    expect(get(messaging.chatHistoryError)).toBe('');
    resolveSecond({ messages: [], next: '', canSend: true });
    await flush();
  });

  it('does not let an older read-marked history request clear a newer error', async () => {
    const { messaging } = await load();
    messaging.conversations.set([{ peer, lastMessage: null, unread: 1, canSend: true }]);
    api.messages.mockResolvedValueOnce({ messages: [message()], next: '', canSend: true });
    let resolveRead!: () => void;
    api.read.mockReturnValueOnce(new Promise<void>((resolve) => { resolveRead = resolve; }));

    messaging.openChat(peer);
    await flush();
    expect(api.read).toHaveBeenCalledWith(peer.id, 'message-1');

    api.messages.mockRejectedValueOnce(new Error('offline'));
    await expect(messaging.loadMessages(peer.id)).rejects.toThrow('offline');
    const historyError = get(messaging.chatHistoryError);
    resolveRead();
    await flush();

    expect(historyError).toBeTruthy();
    expect(get(messaging.chatHistoryError)).toBe(historyError);
  });

  it('clears pagination loading when the active chat changes or closes', async () => {
    const { messaging } = await load();
    const secondPeer = { ...peer, id: 'peer-2', username: 'other', displayName: 'Other' };
    messaging.conversations.set([
      { peer, lastMessage: null, unread: 0, canSend: true },
      { peer: secondPeer, lastMessage: null, unread: 0, canSend: true },
    ]);
    messaging.openChat(peer);
    await flush();
    messaging.nextByPeer.set({ [peer.id]: 'cursor' });
    let resolveMore!: (page: unknown) => void;
    api.messages.mockReturnValueOnce(new Promise((resolve) => { resolveMore = resolve; }));
    const pending = messaging.loadMore(peer.id);
    await flush();
    expect(get(messaging.chatLoadingMore)).toBe(true);

    messaging.openChat(secondPeer);
    expect(get(messaging.chatLoadingMore)).toBe(false);
    messaging.closeChat();
    expect(get(messaging.chatLoadingMore)).toBe(false);
    resolveMore({ messages: [], next: '', canSend: true });
    await pending;
  });

  it('propagates reaction failures so the panel can show an error', async () => {
    const { messaging } = await load();
    api.react.mockRejectedValueOnce(new Error('offline'));

    await expect(messaging.toggleReaction(peer.id, message(), 'heart')).rejects.toThrow('offline');
  });

  it.each([false, true])('reports history failure separately after an accepted reaction (remove=%s)', async (remove) => {
    const { messaging } = await load();
    messaging.openChat(peer);
    await flush();
    api.messages.mockRejectedValueOnce(new Error('history offline'));
    const reacted = message({ reactions: remove ? [{ emoji: 'heart', userIds: ['me'] }] : [] });

    await expect(messaging.toggleReaction(peer.id, reacted, 'heart')).resolves.toBeUndefined();

    expect(remove ? api.unreact : api.react).toHaveBeenCalledWith(peer.id, reacted.id, 'heart');
    expect(get(messaging.chatHistoryError)).toBeTruthy();
  });

  it('does not refresh the next session after a reaction from the old account completes', async () => {
    const { user, messaging } = await load();
    let finishReaction!: () => void;
    api.react.mockReturnValueOnce(new Promise<void>((resolve) => { finishReaction = resolve; }));
    const pending = messaging.toggleReaction(peer.id, message(), 'heart');
    user.authState.set('unauthenticated');
    user.currentUser.set(null);
    await flush();
    api.messages.mockClear();
    finishReaction();
    await pending;
    expect(api.messages).not.toHaveBeenCalled();
  });

  it('keeps optimistic failed messages when history refreshes', async () => {
    const { messaging } = await load();
    api.send.mockRejectedValueOnce(new Error('network'));
    await expect(messaging.sendMessage(peer.id, 'offline', 'retry-client')).rejects.toThrow('network');
    api.messages.mockResolvedValueOnce({ messages: [message({ id: 'server-1' })], next: '', canSend: true });
    await messaging.loadMessages(peer.id);

    const ids = get(messaging.messagesByPeer)[peer.id].map((item) => item.clientId);
    expect(ids).toEqual(expect.arrayContaining(['retry-client', 'client-1']));
  });

  it('drops expired messages and unread counts on the expiry tick', async () => {
    vi.useFakeTimers();
    const { messaging } = await load();
    const expired = message({ expiresAt: new Date(Date.now() - 1).toISOString() });
    messaging.messagesByPeer.set({ [peer.id]: [expired] });
    messaging.conversations.set([{ peer, lastMessage: expired, unread: 2, canSend: true }]);
    vi.advanceTimersByTime(1000);

    expect(get(messaging.messagesByPeer)[peer.id]).toEqual([]);
    expect(get(messaging.conversations)[0].unread).toBe(0);
  });

  it('refreshes unread counts within one minute when an older unread expires', async () => {
    vi.useFakeTimers();
    const { messaging } = await load();
    const expiredIncoming = message({ id: 'expired-incoming', expiresAt: new Date(Date.now() - 1).toISOString() });
    const newerOwn = message({ id: 'newer-own', senderId: 'me', recipientId: peer.id });
    messaging.messagesByPeer.set({ [peer.id]: [expiredIncoming, newerOwn] });
    messaging.conversations.set([{ peer, lastMessage: newerOwn, unread: 2, canSend: true }]);
    api.conversations.mockResolvedValue([{ peer, lastMessage: newerOwn, unread: 0, canSend: true }]);
    vi.advanceTimersByTime(60000);
    await flush();

    expect(get(messaging.conversations)[0].unread).toBe(0);
    expect(api.conversations).toHaveBeenCalledTimes(2);
  });

  it('does not let a stale history response overwrite a newer edited event', async () => {
    const { messaging } = await load();
    let resolveHistory!: (page: unknown) => void;
    api.messages.mockReturnValueOnce(new Promise((resolve) => { resolveHistory = resolve; }));
    const edited = message({ editedAt: new Date(Date.now() + 1000).toISOString(), text: 'edited' });
    const pending = messaging.loadMessages(peer.id);
    messaging.messagesByPeer.set({ [peer.id]: [edited] });
    resolveHistory({ messages: [message({ text: 'stale' })], next: '', canSend: true });
    await pending;

    expect(get(messaging.messagesByPeer)[peer.id][0].text).toBe('edited');
  });

  it('applies refreshed reactions when message timestamps are unchanged', async () => {
    const { messaging } = await load();
    const createdAt = new Date(Date.now() - 1000).toISOString();
    const base = message({ id: 'reaction-1', createdAt, reactions: [] });
    messaging.messagesByPeer.set({ [peer.id]: [base] });
    api.messages.mockResolvedValueOnce({
      messages: [message({ id: 'reaction-1', createdAt, reactions: [{ emoji: 'heart', userIds: ['peer-1'] }] })],
      next: '',
      canSend: true,
    });

    await messaging.loadMessages(peer.id);

    expect(get(messaging.messagesByPeer)[peer.id][0].reactions).toEqual([{ emoji: 'heart', userIds: ['peer-1'] }]);
  });

  it('keeps a reaction event received while history is in flight', async () => {
    const { messaging } = await load();
    const createdAt = new Date(Date.now() - 1000).toISOString();
    const base = message({ id: 'reaction-race', createdAt, reactions: [] });
    messaging.messagesByPeer.set({ [peer.id]: [base] });
    let resolveHistory!: (page: unknown) => void;
    api.messages.mockReturnValueOnce(new Promise((resolve) => { resolveHistory = resolve; }));
    const pending = messaging.loadMessages(peer.id);
    await flush();

    const updated = message({ id: 'reaction-race', createdAt, reactions: [{ emoji: 'fire', userIds: ['peer-1'] }] });
    await emit('chat:event', { ownerId: 'me', kind: 'updated', peerId: peer.id, message: updated });
    resolveHistory({ messages: [base], next: '', canSend: true });
    await pending;

    expect(get(messaging.messagesByPeer)[peer.id][0].reactions).toEqual([{ emoji: 'fire', userIds: ['peer-1'] }]);
  });

  it('refreshes reactions after a reconnect sync', async () => {
    const { messaging } = await load();
    const createdAt = new Date(Date.now() - 1000).toISOString();
    const base = message({ id: 'reaction-sync', createdAt, reactions: [] });
    const refreshed = message({ id: 'reaction-sync', createdAt, reactions: [{ emoji: 'party', userIds: ['peer-1'] }] });
    messaging.messagesByPeer.set({ [peer.id]: [base] });
    messaging.conversations.set([{ peer, lastMessage: base, unread: 0, canSend: true }]);
    api.messages.mockResolvedValueOnce({ messages: [base], next: '', canSend: true });
    messaging.openChat(peer);
    await flush();
    api.messages.mockResolvedValue({ messages: [refreshed], next: '', canSend: true });

    await emit('chat:event', { ownerId: 'me', kind: 'sync', peerId: peer.id });

    expect(get(messaging.messagesByPeer)[peer.id][0].reactions).toEqual([{ emoji: 'party', userIds: ['peer-1'] }]);
  });

  it('does not apply an in-flight history response after logout', async () => {
    const { user, messaging } = await load();
    let resolveHistory!: (page: unknown) => void;
    api.messages.mockReturnValueOnce(new Promise((resolve) => { resolveHistory = resolve; }));
    messaging.openChat(peer);
    await flush();
    user.currentUser.set(null);
    user.authState.set('unauthenticated');
    resolveHistory({ messages: [message({ id: 'stale-history' })], next: '', canSend: true });
    await flush();

    expect(get(messaging.messagesByPeer)).toEqual({});
  });

  it('only stops a typing notification it actually sent, once per burst', async () => {
    const { messaging } = await load();
    messaging.openChat(peer);
    await messaging.setTyping(peer.id, false);
    await messaging.setTyping(peer.id, true);
    await messaging.setTyping(peer.id, false);
    await messaging.setTyping(peer.id, true);
    messaging.closeChat();
    expect(api.typing.mock.calls).toEqual([[peer.id, true], [peer.id, false]]);
  });

  it('does not clear the other person’s typing indicator when clearing the draft', async () => {
    const { messaging } = await load();
    messaging.openChat(peer);
    await emit('chat:event', { ownerId: 'me', kind: 'typing', peerId: peer.id, typing: true });
    await messaging.setTyping(peer.id, true);
    await messaging.setTyping(peer.id, false);
    expect(get(messaging.chatTyping)[peer.id]).toBe(true);
    await emit('chat:event', { ownerId: 'me', kind: 'typing', peerId: peer.id, typing: false });
    expect(get(messaging.chatTyping)[peer.id]).toBeUndefined();
  });

  it('sends typing false when a chat closes', async () => {
    const { messaging } = await load();
    await messaging.setTyping(peer.id, true);
    messaging.openChat(peer);
    messaging.closeChat();

    expect(api.typing).toHaveBeenCalledWith(peer.id, false);
  });
});


describe('a send in flight', () => {
  it('is one per conversation, with its progress, until the token that began it ends it', async () => {
    const { messaging } = await load();
    const token = messaging.beginSend(peer.id) as number;

    expect(messaging.beginSend(peer.id)).toBeNull();
    messaging.sendProgress(peer.id, token, 1, 2);
    expect(get(messaging.chatSends)).toEqual({ [peer.id]: { current: 1, total: 2 } });
    messaging.endSend(peer.id, token + 1);
    expect(get(messaging.chatSends)).toEqual({ [peer.id]: { current: 1, total: 2 } });

    messaging.endSend(peer.id, token, 'hello');

    expect(get(messaging.chatSends)).toEqual({});
    expect(get(messaging.chatSent)).toEqual({ id: token, peerId: peer.id, text: 'hello' });
    expect(messaging.beginSend(peer.id)).not.toBeNull();
  });

  it('ends with the session: the next account starts with none, and the old send ends nothing of its own', async () => {
    const { user, messaging } = await load();
    const old = messaging.beginSend(peer.id) as number;

    user.currentUser.set(null);
    user.authState.set('unauthenticated');

    await vi.waitFor(() => expect(get(messaging.chatSends)).toEqual({}));
    const next = messaging.beginSend(peer.id);
    expect(next).not.toBeNull();
    messaging.endSend(peer.id, old, 'late');
    expect(get(messaging.chatSends)).toEqual({ [peer.id]: { current: 0, total: 0 } });
    expect(get(messaging.chatSent)).toBeNull();
  });
});

describe('work that outlives its session', () => {
  it('a send is live until it ends or its session does, and a watch answers for the session it was set in', async () => {
    const { user, messaging } = await load();
    const token = messaging.beginSend(peer.id) as number;
    const live = messaging.sessionWatch();
    expect(messaging.sendLive(peer.id, token)).toBe(true);
    expect(messaging.sendLive(peer.id, token + 1)).toBe(false);
    expect(live()).toBe(true);

    user.currentUser.set(null);
    user.authState.set('unauthenticated');
    await vi.waitFor(() => expect(live()).toBe(false));

    expect(messaging.sendLive(peer.id, token)).toBe(false);
    const next = messaging.beginSend(peer.id) as number;
    expect(messaging.sendLive(peer.id, token)).toBe(false);
    expect(messaging.sendLive(peer.id, next)).toBe(true);
    messaging.endSend(peer.id, next);
    expect(messaging.sendLive(peer.id, next)).toBe(false);
  });
});

describe('what went wrong in a conversation', () => {
  it('is kept per conversation, cleared by an empty text, and goes with the session', async () => {
    const { user, messaging } = await load();
    messaging.setChatError(peer.id, 'Could not send.');
    messaging.setChatError('peer-2', 'Could not edit.');
    expect(get(messaging.chatErrors)).toEqual({ [peer.id]: 'Could not send.', 'peer-2': 'Could not edit.' });

    messaging.setChatError(peer.id, '');
    expect(get(messaging.chatErrors)).toEqual({ 'peer-2': 'Could not edit.' });

    user.currentUser.set(null);
    user.authState.set('unauthenticated');
    await vi.waitFor(() => expect(get(messaging.chatErrors)).toEqual({}));
  });
});

describe('chat recovery regressions', () => {
  it('keeps saved conversations and separates background and history errors', async () => {
    vi.useFakeTimers();
    const { messaging } = await load();
    const saved = get(messaging.conversations);
    api.conversations.mockRejectedValue(new Error('background offline'));
    await vi.advanceTimersByTimeAsync(60000);
    expect(get(messaging.conversations)).toEqual(saved);
    expect(get(messaging.chatConversationsError)).toBeTruthy();
    expect(get(messaging.chatHistoryError)).toBe('');
    messaging.chatHistoryError.set('history offline');
    messaging.closeChat();
    expect(get(messaging.chatHistoryError)).toBe('');
    expect(get(messaging.chatConversationsError)).toBeTruthy();
  });

  it.each([false, true])('creates the first incoming conversation immediately (visible=%s)', async (visible) => {
    const { messaging } = await load();
    messaging.openChat(peer);
    await flush();
    messaging.conversations.set([]);
    if (!visible) messaging.closeChat();
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: message() });
    expect(get(messaging.conversations)).toHaveLength(1);
    expect(get(messaging.conversations)[0].lastMessage?.id).toBe('message-1');
    expect(get(messaging.unreadCount)).toBe(visible ? 0 : 1);
  });

  it('serializes two fast reaction clicks as add then remove', async () => {
    const { messaging } = await load();
    let finish!: () => void;
    api.react.mockReturnValueOnce(new Promise<void>((resolve) => { finish = resolve; }));
    const stale = message();
    const first = messaging.toggleReaction(peer.id, stale, 'heart');
    const second = messaging.toggleReaction(peer.id, stale, 'heart');
    await flush();
    expect(api.react).toHaveBeenCalledTimes(1);
    expect(api.unreact).not.toHaveBeenCalled();
    finish();
    await Promise.all([first, second]);
    expect(api.react).toHaveBeenCalledTimes(1);
    expect(api.unreact).toHaveBeenCalledExactlyOnceWith(peer.id, stale.id, 'heart');
  });

  it.each(['read', 'updated', 'sync'])('keeps the older page across a %s event', async (kind) => {
    const { messaging } = await load();
    const latest = message();
    api.messages.mockResolvedValue({ messages: [latest], next: 'older', canSend: true });
    messaging.openChat(peer);
    await flush();
    let finishOlder!: (value: unknown) => void;
    api.messages.mockReturnValueOnce(new Promise((resolve) => { finishOlder = resolve; }));
    const pending = messaging.loadMore(peer.id);
    await emit('chat:event', { ownerId: 'me', kind, peerId: peer.id });
    expect(get(messaging.chatLoadingMore)).toBe(true);
    const older = message({ id: 'older-1', clientId: 'old-client', createdAt: new Date(Date.now() - 60000).toISOString() });
    finishOlder({ messages: [older], next: 'oldest', canSend: true });
    await pending;
    expect(get(messaging.messagesByPeer)[peer.id].map((item) => item.id)).toEqual(['older-1', 'message-1']);
    expect(get(messaging.nextByPeer)[peer.id]).toBe('oldest');
    expect(get(messaging.chatLoadingMore)).toBe(false);
  });

  it('keeps the draft while sending and after failure, then clears it after retry succeeds', async () => {
    const { messaging } = await load();
    messaging.setDraft(peer.id, 'hello');
    let fail!: (err: Error) => void;
    api.send.mockReturnValueOnce(new Promise((_, reject) => { fail = reject; }));
    const pending = messaging.sendMessage(peer.id, 'hello', 'draft-client');
    expect(messaging.getDraft(peer.id)).toBe('hello');
    expect(get(messaging.pendingMessages).has('draft-client')).toBe(true);
    const rejected = expect(pending).rejects.toThrow('offline');
    fail(new Error('offline'));
    await rejected;
    expect(messaging.getDraft(peer.id)).toBe('hello');
    expect(get(messaging.pendingMessages).has('draft-client')).toBe(false);
    expect(get(messaging.failedMessages).has('draft-client')).toBe(true);
    api.send.mockResolvedValueOnce(message({ senderId: 'me', recipientId: peer.id, clientId: 'draft-client' }));
    await messaging.retryMessage(peer.id, 'draft-client');
    expect(messaging.getDraft(peer.id)).toBe('');
  });

  it('does not clear a newer draft when an older send succeeds', async () => {
    const { messaging } = await load();
    messaging.setDraft(peer.id, 'hello');
    let finish!: (value: unknown) => void;
    api.send.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const pending = messaging.sendMessage(peer.id, 'hello', 'old-draft');
    messaging.setDraft(peer.id, 'next message');
    finish(message({ senderId: 'me', recipientId: peer.id, clientId: 'old-draft' }));
    await pending;
    expect(messaging.getDraft(peer.id)).toBe('next message');
  });

  it('sends the attachment ids and shows the pictures in the local message', async () => {
    const { messaging } = await load();
    const first = { id: 'att-1', url: 'data:image/png;base64,AAAA', width: 2, height: 2, bytes: 4 };
    const second = { id: 'att-2', url: 'data:image/png;base64,BBBB', width: 2, height: 2, bytes: 4 };
    let finish!: (value: unknown) => void;
    api.send.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));

    messaging.openChat(peer);
    await flush();
    const pending = messaging.sendMessage(peer.id, '', 'pic-client', [first, second]);
    const local = get(messaging.messagesByPeer)[peer.id].find((item) => item.clientId === 'pic-client');
    expect(local?.attachments).toEqual([first, second]);
    expect(local?.text).toBe('');
    expect(api.send).toHaveBeenCalledWith(peer.id, 'pic-client', '', ['att-1', 'att-2']);

    const sent = message({
      senderId: 'me', recipientId: peer.id, id: 'sent-pic', clientId: 'pic-client', text: '',
      attachments: [{ ...first, url: 'https://cdn.example/1.png' }, { ...second, url: 'https://cdn.example/2.png' }],
    });
    finish(sent);
    await pending;
    expect(get(messaging.messagesByPeer)[peer.id]).toEqual([sent]);
  });

  it('refuses a message with neither text nor pictures', async () => {
    const { messaging } = await load();
    await expect(messaging.sendMessage(peer.id, '  ', 'empty-client', [])).rejects.toThrow('message_empty');
    expect(api.send).not.toHaveBeenCalled();
  });

  it('retries a failed picture message with the same attachment ids', async () => {
    const { messaging } = await load();
    const first = { id: 'att-1', url: 'data:image/png;base64,AAAA', width: 2, height: 2, bytes: 4 };
    const sent = message({ senderId: 'me', recipientId: peer.id, id: 'sent-1', clientId: 'pic-retry', text: '', attachments: [first] });
    api.send.mockRejectedValueOnce(new Error('network')).mockResolvedValueOnce(sent);

    await expect(messaging.sendMessage(peer.id, '', 'pic-retry', [first])).rejects.toThrow('network');
    await messaging.retryMessage(peer.id, 'pic-retry');

    expect(api.send).toHaveBeenNthCalledWith(1, peer.id, 'pic-retry', '', ['att-1']);
    expect(api.send).toHaveBeenNthCalledWith(2, peer.id, 'pic-retry', '', ['att-1']);
    expect(get(messaging.failedMessages).has('pic-retry')).toBe(false);
  });

  it('names a picture-only message in the notification', async () => {
    await load();
    const incoming = message({
      id: 'pic-in', clientId: 'pic-in-client', text: '',
      attachments: [{ id: 'att-1', url: 'https://cdn.example/1.png', width: 2, height: 2, bytes: 4 }],
    });
    await emit('chat:event', { ownerId: 'me', kind: 'message', peerId: peer.id, message: incoming });

    expect(api.notify).toHaveBeenCalledWith(peer.id, 'Friend', msg('social.chatImageLabel'));
  });

  it('allows emptying the text of a message that has pictures and nothing else', async () => {
    const { messaging } = await load();
    const withPicture = message({
      id: 'own-pic', clientId: 'own-pic-client', senderId: 'me', recipientId: peer.id, text: 'caption',
      attachments: [{ id: 'att-1', url: 'https://cdn.example/1.png', width: 2, height: 2, bytes: 4 }],
    });
    const plain = message({ id: 'own-text', clientId: 'own-text-client', senderId: 'me', recipientId: peer.id, text: 'plain' });
    messaging.messagesByPeer.set({ [peer.id]: [withPicture, plain] });
    api.edit.mockResolvedValueOnce({ ...withPicture, text: '' });

    await messaging.editMessage(peer.id, 'own-pic', '  ');
    expect(api.edit).toHaveBeenCalledWith(peer.id, 'own-pic', '');
    await expect(messaging.editMessage(peer.id, 'own-text', '  ')).rejects.toThrow('message_empty');
  });

  it('keeps picture drafts per dialog and drops them when the session changes', async () => {
    const { user, messaging } = await load();
    const draft = { key: 'k1', name: 'a.png', bytes: 4, encoded: 'AAAA', previewUrl: 'data:image/png;base64,AAAA' };
    messaging.setAttachmentDrafts(peer.id, [draft]);
    expect(get(messaging.attachmentDrafts)[peer.id]).toEqual([draft]);
    messaging.setAttachmentDrafts(peer.id, []);
    expect(get(messaging.attachmentDrafts)).toEqual({});
    messaging.setAttachmentDrafts(peer.id, [draft]);
    user.currentUser.set(null);
    user.authState.set('unauthenticated');
    await vi.waitFor(() => expect(get(messaging.attachmentDrafts)).toEqual({}));
  });
});

describe('history page reconciliation', () => {
  it('keeps the latest edit, confirms a pending row and retains equal-time order', async () => {
    const { messaging } = await load();
    const createdAt = new Date().toISOString();
    const first = message({ createdAt, text: 'edited', editedAt: new Date(Date.now() + 1000).toISOString() });
    const local = message({ createdAt, id: 'local:1', clientId: 'pending', text: 'pending' });
    messaging.messagesByPeer.set({ [peer.id]: [first, local] });
    api.messages.mockResolvedValueOnce({ messages: [
      message({ createdAt, text: 'old' }),
      message({ createdAt, id: 'server', clientId: 'pending', text: 'sent' }),
      message({ createdAt, id: 'other', clientId: 'other', text: 'second' }),
      message({ createdAt, id: 'gone', clientId: 'gone', expiresAt: new Date(0).toISOString() }),
    ] });
    await messaging.loadMessages(peer.id);
    expect(get(messaging.messagesByPeer)[peer.id].map((row) => row.text)).toEqual(['edited', 'sent', 'second']);
  });
});
