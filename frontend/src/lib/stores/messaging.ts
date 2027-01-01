import { AppEvents, on } from '../events';
import { derived, get, writable } from 'svelte/store';
import { inWails } from '../services/backend';
import { subscriptions } from './listenFirst';
import { needsSocialConsent } from './social';
import { authState, currentUser } from './user';
import { presenceStatus } from './presence';
import { msg } from '../i18n';
import { newChatId } from '../social/chatId';
import { attachmentsOf, messagePreview, type ChatAttachmentDraft } from '../social/chatImage';
import {
  HISTORY_DAYS,
  isMessageAlive,
  messages as fetchMessages,
  conversations as fetchConversations,
  notify,
  read,
  send as sendMessageCall,
  edit as editMessageCall,
  react as reactMessageCall,
  unreact as unreactMessageCall,
  start,
  stop,
  typing as typingCall,
  type Attachment,
  type ChatEvent,
  type ChatPeer,
  type Conversation,
  type Message,
  type MessagePage,
  type ReactionKey,
  normalizeMessage,
} from '../services/messaging';

export const conversations = writable<Conversation[]>([]);
export const messagesByPeer = writable<Record<string, Message[]>>({});
export const nextByPeer = writable<Record<string, string>>({});
export const activePeer = writable<ChatPeer | null>(null);
export const chatOpen = writable(false);
export const chatLoading = writable(false);
export const chatLoadingMore = writable(false);
export const chatConnected = writable(true);
export const chatTyping = writable<Record<string, boolean>>({});
export const chatHistoryError = writable('');
export const chatConversationsError = writable('');
export const canSendByPeer = writable<Record<string, boolean>>({});
export const chatToast = writable<{ id: number; peer: ChatPeer; message: Message } | null>(null);
export const chatPanelVisible = writable(false);
export const pendingMessages = writable<Set<string>>(new Set());
export const failedMessages = writable<Set<string>>(new Set());
export const editingMessageId = writable<string | null>(null);
export const attachmentDrafts = writable<Record<string, ChatAttachmentDraft[]>>({});

export interface ChatSend {
  /** Images uploaded so far for the message, of how many (none: 0 of 0). */
  current: number;
  total: number;
}

// Sends in flight, by conversation. They belong to the session, not to the panel that started them:
// the panel is drawn again on a language change and around Big Picture, and must still refuse a second
// Send of the same images.
export const chatSends = writable<Record<string, ChatSend>>({});
// The last send that went through, for the panel showing its conversation to empty the field of what
// was sent: the panel that started it may be gone by then.
export const chatSent = writable<{ id: number; peerId: string; text: string } | null>(null);
let sendTokens = new Map<string, number>();
let sendSerial = 0;

// What went wrong in a conversation (a send, an edit, a reaction), by conversation: it shows while
// that conversation is open and again when it is reopened, never in another one.
export const chatErrors = writable<Record<string, string>>({});

/** Sets what went wrong in the conversation with `peerId`; '' clears it. */
export function setChatError(peerId: string, text: string): void {
  chatErrors.update((all) => {
    if ((all[peerId] ?? '') === text) return all;
    const { [peerId]: _cleared, ...rest } = all;
    return text ? { ...rest, [peerId]: text } : rest;
  });
}

/** Marks a send to `peerId` as in flight and answers its token; null when one already is. */
export function beginSend(peerId: string): number | null {
  if (sendTokens.has(peerId)) return null;
  const token = ++sendSerial;
  sendTokens.set(peerId, token);
  chatSends.update((all) => ({ ...all, [peerId]: { current: 0, total: 0 } }));
  return token;
}

/**
 * Whether the send `token` began is still the one in flight to `peerId`. It is not once its session
 * has ended: what it awaited then answers into another account's session, where it must send nothing
 * and write nothing.
 */
export function sendLive(peerId: string, token: number): boolean {
  return sendTokens.get(peerId) === token;
}

/**
 * For work that awaits and then writes into the session (an edit, a retry, a reaction): call it
 * before, ask it after. It answers whether the session it was called in is still the one running.
 */
export function sessionWatch(): () => boolean {
  const at = generation;
  return () => at === generation;
}

export function sendProgress(peerId: string, token: number, current: number, total: number): void {
  if (sendTokens.get(peerId) !== token) return;
  chatSends.update((all) => ({ ...all, [peerId]: { current, total } }));
}

/**
 * Ends the send `token` began; `sent` is the text that went through, when it did. A send of a session
 * that has gone ends nothing of the next one.
 */
export function endSend(peerId: string, token: number, sent?: string): void {
  if (sendTokens.get(peerId) !== token) return;
  sendTokens.delete(peerId);
  if (sent !== undefined) chatSent.set({ id: token, peerId, text: sent });
  chatSends.update((all) => {
    const { [peerId]: _ended, ...rest } = all;
    return rest;
  });
}

export const unreadCount = derived(conversations, ($conversations) =>
  $conversations.reduce((sum, item) => sum + Math.max(0, item.unread), 0),
);

const DRAFT_PREFIX = 'typhon.chat.draft';
const TYPING_EXPIRY_MS = 6000;
const TYPING_THROTTLE_MS = 3000;
let started = false;
let passive = false;
let generation = 0;
let authKey = '';
let toastId = 0;
let panelVisible = false;
let typingTimers = new Map<string, ReturnType<typeof setTimeout>>();
const outgoingTyping = new Map<string, { sentAt: number; active: boolean }>();
let notifyIds = new Set<string>();
let messageLoad = new Map<string, number>();
let reactionChanges = new Map<string, { mine: boolean; tail: Promise<void> }>();
let knownPeers = new Map<string, ChatPeer>();
let loadingMorePeer = '';
let toastTimer: ReturnType<typeof setTimeout> | undefined;
let startRetryTimer: ReturnType<typeof setTimeout> | null = null;
let unreadMessageIds = new Map<string, Set<string>>();
// The last incoming message acknowledged by this account, or currently being marked read.
const readThrough = new Map<string, string>();
let messageRevisions = new Map<string, number>();
let streamStops = Promise.resolve();

export function setAttachmentDrafts(peerId: string, drafts: ChatAttachmentDraft[]): void {
  attachmentDrafts.update((all) => {
    const next = { ...all };
    if (drafts.length > 0) next[peerId] = drafts;
    else delete next[peerId];
    return next;
  });
}

export function draftKey(peerId: string, accountId = get(currentUser)?.id ?? ''): string {
  return `${DRAFT_PREFIX}:${accountId}:${peerId}`;
}

export function getDraft(peerId: string): string {
  if (typeof localStorage === 'undefined') return '';
  try {
    return localStorage.getItem(draftKey(peerId)) ?? '';
  } catch {
    return '';
  }
}

export function setDraft(peerId: string, value: string): void {
  if (typeof localStorage === 'undefined') return;
  try {
    if (value) localStorage.setItem(draftKey(peerId), value);
    else localStorage.removeItem(draftKey(peerId));
  } catch {
    // Drafts are a convenience and may be unavailable in private storage.
  }
}

function sortMessages(list: Message[]): Message[] {
  return [...list]
    .map(normalizeMessage)
    .filter((message) => isMessageAlive(message))
    .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
}

function pruneExpired(): void {
  const currentMessages = get(messagesByPeer);
  let messagesChanged = false;
  const nextMessages: Record<string, Message[]> = {};
  for (const [peerId, list] of Object.entries(currentMessages)) {
    const hasExpired = list.some((message) => !isMessageAlive(message));
    const alive = hasExpired ? sortMessages(list) : list;
    nextMessages[peerId] = alive;
    if (alive.length !== list.length) messagesChanged = true;
  }
  if (messagesChanged) messagesByPeer.set(nextMessages);
  const currentConversations = get(conversations);
  let conversationsChanged = false;
  const updatedConversations = currentConversations.map((conversation) => {
    const messages = (messagesChanged ? nextMessages : currentMessages)[conversation.peer.id] ?? [];
    const aliveLast = conversation.lastMessage && isMessageAlive(conversation.lastMessage) ? conversation.lastMessage : null;
    const unreadIds = unreadMessageIds.get(conversation.peer.id);
    let knownExpired = 0;
    if (unreadIds) {
      for (const id of [...unreadIds]) {
        if (!messages.some((item) => item.id === id)) {
          unreadIds.delete(id);
          knownExpired += 1;
        }
      }
    }
    const unread = aliveLast ? Math.max(0, conversation.unread - knownExpired) : 0;
    if (aliveLast?.id !== conversation.lastMessage?.id || unread !== conversation.unread) conversationsChanged = true;
    return { ...conversation, lastMessage: aliveLast, unread };
  });
  if (conversationsChanged) conversations.set(updatedConversations);
}

function messageRevisionKey(peerId: string, messageId: string): string {
  return `${peerId}:${messageId}`;
}

function keepExisting(current: Message, incoming: Message, protectedIds?: Set<string>): boolean {
  if (current.id.startsWith('local:')) return false;
  // Replaying the pending outbox must not replace the server confirmation.
  if (incoming.id.startsWith('local:') || protectedIds?.has(current.id)) return true;
  const currentAt = Date.parse(current.editedAt ?? current.createdAt);
  const incomingAt = Date.parse(incoming.editedAt ?? incoming.createdAt);
  return (Number.isNaN(currentAt) ? 0 : currentAt) > (Number.isNaN(incomingAt) ? 0 : incomingAt);
}

function mergeMessage(
  list: Message[],
  incoming: Message,
  preserveNewer = false,
  protectedIds?: Set<string>,
): Message[] {
  incoming = normalizeMessage(incoming);
  const index = list.findIndex((message) => message.id === incoming.id || message.clientId === incoming.clientId);
  if (index < 0) return sortMessages([...list, incoming]);
  if (preserveNewer && keepExisting(list[index], incoming, protectedIds)) return sortMessages(list);
  const next = [...list];
  next[index] = incoming;
  return sortMessages(next);
}

function mergeHistory(messages: Message[], protectedIds: Set<string>): Message[] {
  const rows: Message[] = [];
  const byId = new Map<string, number>();
  const byClient = new Map<string, number>();
  for (const message of messages) {
    const server = byId.get(message.id);
    const client = byClient.get(message.clientId);
    const index = server ?? client;
    if (index !== undefined) {
      const current = rows[index];
      // A collision across two rows or a changed timestamp depends on the
      // previous chronological order, including its stable tie breaks.
      if ((server !== undefined && client !== undefined && server !== client)
        || current.createdAt !== message.createdAt || !isMessageAlive(message)) {
        return messages.reduce<Message[]>((list, item) => mergeMessage(list, item, true, protectedIds), []);
      }
      if (keepExisting(current, message, protectedIds)) continue;
      byId.delete(current.id);
      byClient.delete(current.clientId);
    } else if (!isMessageAlive(message)) continue;
    const slot = index ?? rows.length;
    rows[slot] = message;
    byId.set(message.id, slot);
    byClient.set(message.clientId, slot);
  }
  return sortMessages(rows);
}

function setMessage(peerId: string, message: Message): void {
  const key = messageRevisionKey(peerId, message.id);
  messageRevisions.set(key, (messageRevisions.get(key) ?? 0) + 1);
  messagesByPeer.update((all) => ({ ...all, [peerId]: mergeMessage(all[peerId] ?? [], message) }));
}

function peerFor(peerId: string): ChatPeer | null {
  const fromConversation = get(conversations).find((conversation) => conversation.peer.id === peerId)?.peer;
  if (fromConversation) return fromConversation;
  if (get(activePeer)?.id === peerId) return get(activePeer);
  return knownPeers.get(peerId) ?? null;
}

function visibleOpenPeer(peerId: string): boolean {
  return panelVisible && get(chatOpen) && get(activePeer)?.id === peerId &&
    typeof document !== 'undefined' && document.visibilityState === 'visible' && document.hasFocus();
}

function updateConversation(peerId: string, apply: (conversation: Conversation) => Conversation): void {
  conversations.update((list) => list.map((conversation) =>
    conversation.peer.id === peerId ? apply(conversation) : conversation,
  ));
}

function ensureConversation(peerId: string, lastMessage: Message | null = null, peer = peerFor(peerId)): void {
  if (!peer) return;
  knownPeers.set(peerId, peer);
  conversations.update((list) => {
    const index = list.findIndex((conversation) => conversation.peer.id === peerId);
    if (index < 0) {
      return [{
        peer,
        lastMessage,
        unread: 0,
        canSend: get(canSendByPeer)[peerId] ?? true,
      }, ...list];
    }
    if (!lastMessage) return list;
    const next = [...list];
    next[index] = { ...next[index], lastMessage };
    return next;
  });
}

function clearTyping(peerId: string): void {
  const timer = typingTimers.get(peerId);
  if (timer) clearTimeout(timer);
  typingTimers.delete(peerId);
  chatTyping.update((value) => {
    if (!value[peerId]) return value;
    const next = { ...value };
    delete next[peerId];
    return next;
  });
}

function scheduleStartRetry(expectedGeneration: number): void {
  if (startRetryTimer || !authKey) return;
  startRetryTimer = setTimeout(() => {
    startRetryTimer = null;
    if (expectedGeneration !== generation || !authKey) return;
    void retryMessaging();
  }, 5000);
}

function handleTyping(peerId: string, value: boolean): void {
  if (!value) {
    clearTyping(peerId);
    return;
  }
  chatTyping.update((current) => ({ ...current, [peerId]: true }));
  const timer = typingTimers.get(peerId);
  if (timer) clearTimeout(timer);
  typingTimers.set(peerId, setTimeout(() => clearTyping(peerId), TYPING_EXPIRY_MS));
}

function replaceLocalMessage(clientId: string, message: Message): void {
  messagesByPeer.update((all) => {
    const next = { ...all };
    for (const [peerId, list] of Object.entries(all)) {
      if (list.some((item) => item.clientId === clientId)) next[peerId] = mergeMessage(list, message);
    }
    return next;
  });
}

function markPending(clientId: string, value: boolean): void {
  pendingMessages.update((set) => {
    const next = new Set(set);
    if (value) next.add(clientId);
    else next.delete(clientId);
    return next;
  });
}

function markFailed(clientId: string, value: boolean): void {
  failedMessages.update((set) => {
    const next = new Set(set);
    if (value) next.add(clientId);
    else next.delete(clientId);
    return next;
  });
}

function localMessage(peerId: string, clientId: string, text: string, attachments: Attachment[] = []): Message {
  const now = new Date().toISOString();
  const ownId = get(currentUser)?.id ?? 'me';
  return {
    id: `local:${clientId}`,
    clientId,
    senderId: ownId,
    recipientId: peerId,
    text,
    createdAt: now,
    expiresAt: new Date(Date.now() + HISTORY_DAYS * 24 * 60 * 60 * 1000).toISOString(),
    reactions: [],
    ...(attachments.length > 0 ? { attachments } : {}),
  };
}

async function reloadConversations(expected = generation): Promise<void> {
  if (expected !== generation) return;
  try {
    const loaded = (await fetchConversations()).filter((conversation) => !conversation.lastMessage || isMessageAlive(conversation.lastMessage));
    if (expected === generation) {
      conversations.set(loaded);
      for (const { peer, lastMessage, unread } of loaded) {
        knownPeers.set(peer.id, peer);
        if (!unread && lastMessage?.senderId === peer.id) readThrough.set(peer.id, lastMessage.id);
      }
      chatConversationsError.set('');
    }
  } catch (err) {
    console.warn('messaging conversations failed', err);
    if (expected === generation) chatConversationsError.set(msg('social.chatConversationsError'));
  }
}

export async function refreshConversations(): Promise<void> {
  await reloadConversations();
}

export async function loadMessages(peerId: string, before = '', append = false, markReadAfter = false): Promise<void> {
  const expectedGeneration = generation;
  // Refreshing the newest messages must not invalidate an older-page request.
  const requestKey = `${peerId}:${append ? 'older' : 'latest'}`;
  const request = (messageLoad.get(requestKey) ?? 0) + 1;
  messageLoad.set(requestKey, request);
  const requestRevisions = new Map(
    (get(messagesByPeer)[peerId] ?? []).map((item) => [item.id, messageRevisions.get(messageRevisionKey(peerId, item.id)) ?? 0]),
  );
  const activeAtStart = get(activePeer)?.id === peerId;
  if (append) {
    if (activeAtStart) {
      loadingMorePeer = peerId;
      chatLoadingMore.set(true);
    }
  } else if (activeAtStart) {
    chatLoading.set(true);
  }
  try {
    const page: MessagePage = await fetchMessages(peerId, before);
    if (expectedGeneration !== generation || messageLoad.get(requestKey) !== request) return;
    const filtered = sortMessages(page.messages);
    const hadMessages = (get(messagesByPeer)[peerId] ?? []).length > 0;
    messagesByPeer.update((all) => {
      const current = all[peerId] ?? [];
      const keepLocal = current.filter((message) => message.id.startsWith('local:'));
      const base = append ? current : current.filter((message) => !message.id.startsWith('local:'));
      const protectedIds = new Set(
        current
          .filter((message) => (messageRevisions.get(messageRevisionKey(peerId, message.id)) ?? 0) > (requestRevisions.get(message.id) ?? 0))
          .map((message) => message.id),
      );
      const merged = mergeHistory([...base, ...filtered, ...keepLocal], protectedIds);
      return { ...all, [peerId]: merged };
    });
    nextByPeer.update((all) => {
      const next = append || !hadMessages ? page.next ?? '' : all[peerId] ?? page.next ?? '';
      return { ...all, [peerId]: next };
    });
    if (page.canSend !== undefined) {
      canSendByPeer.update((all) => ({ ...all, [peerId]: page.canSend === true }));
      updateConversation(peerId, (conversation) => ({ ...conversation, canSend: page.canSend ?? conversation.canSend }));
    }
    if (!append && markReadAfter) await markPeerRead(peerId);
    if (expectedGeneration === generation && messageLoad.get(requestKey) === request && get(activePeer)?.id === peerId) {
      chatHistoryError.set('');
    }
  } catch (err) {
    console.warn('messaging history failed', err);
    if (expectedGeneration === generation && messageLoad.get(requestKey) === request && get(activePeer)?.id === peerId) {
      chatHistoryError.set(msg('social.chatHistoryError'));
    }
    throw err;
  } finally {
    if (expectedGeneration === generation && messageLoad.get(requestKey) === request) {
      if (append && loadingMorePeer === peerId && get(activePeer)?.id === peerId) {
        loadingMorePeer = '';
        chatLoadingMore.set(false);
      }
      else if (!append && get(activePeer)?.id === peerId) chatLoading.set(false);
    }
  }
}

export async function loadMore(peerId: string): Promise<void> {
  const cursor = get(nextByPeer)[peerId];
  if (!cursor || get(activePeer)?.id !== peerId || get(chatLoadingMore)) return;
  await loadMessages(peerId, cursor, true);
}

export function openChat(peer: ChatPeer): void {
  knownPeers.set(peer.id, peer);
  activePeer.set(peer);
  chatOpen.set(true);
  chatHistoryError.set('');
  loadingMorePeer = '';
  chatLoadingMore.set(false);
  panelVisible = true;
  chatPanelVisible.set(true);
  clearTyping(peer.id);
  void loadMessages(peer.id, '', false, true).catch(() => undefined);
}

export function openChatById(peerId: string): void {
  const peer = peerFor(peerId);
  if (peer) openChat(peer);
}

export function closeChat(): void {
  const peer = get(activePeer);
  if (peer) void setTyping(peer.id, false);
  resetPanel();
}

function resetPanel() {
  activePeer.set(null);
  chatOpen.set(false);
  chatHistoryError.set('');
  panelVisible = false;
  chatPanelVisible.set(false);
  loadingMorePeer = '';
  chatLoading.set(false);
  chatLoadingMore.set(false);
  editingMessageId.set(null);
}

export function setPanelVisible(value: boolean): void {
  panelVisible = value;
  chatPanelVisible.set(value);
  if (value) {
    const peer = get(activePeer);
    if (peer) void markPeerRead(peer.id);
  }
}

export async function markPeerRead(peerId: string): Promise<void> {
  if (!visibleOpenPeer(peerId)) return;
  const list = get(messagesByPeer)[peerId] ?? [];
  const ownId = get(currentUser)?.id;
  const last = [...list].reverse().find((message) => message.senderId !== ownId && !message.id.startsWith('local:'));
  if (!last || readThrough.get(peerId) === last.id) return;
  const expectedGeneration = generation;
  readThrough.set(peerId, last.id);
  const current = () => expectedGeneration === generation && readThrough.get(peerId) === last.id;
  try {
    await read(peerId, last.id);
    if (!current()) return;
    if (!visibleOpenPeer(peerId)) {
      readThrough.delete(peerId);
      return;
    }
    unreadMessageIds.delete(peerId);
    updateConversation(peerId, (conversation) => ({ ...conversation, unread: 0 }));
  } catch (err) {
    if (current()) readThrough.delete(peerId);
    console.warn('messaging read failed', err);
  }
}

export async function sendMessage(
  peerId: string,
  text: string,
  clientId: string = newChatId(),
  attachments: Attachment[] = [],
): Promise<Message> {
  const value = text.trim();
  if (!value && attachments.length === 0) throw new Error('message_empty');
  if (Array.from(value).length > 2000) throw new Error('message_too_long');
  const expectedGeneration = generation;
  const outgoingPeer = peerFor(peerId);
  const submittedDraft = getDraft(peerId);
  const optimistic = localMessage(peerId, clientId, value, attachments);
  setMessage(peerId, optimistic);
  markPending(clientId, true);
  markFailed(clientId, false);
  void setTyping(peerId, false);
  try {
    const sent = await sendMessageCall(peerId, clientId, value, attachments.map((item) => item.id));
    if (expectedGeneration !== generation) throw new Error('session_changed');
    if (getDraft(peerId) === submittedDraft && submittedDraft.trim() === sent.text.trim()) setDraft(peerId, '');
    replaceLocalMessage(clientId, sent);
    ensureConversation(peerId, sent, outgoingPeer);
    updateConversation(peerId, (conversation) => ({ ...conversation, lastMessage: sent }));
    return sent;
  } catch (err) {
    if (expectedGeneration === generation) markFailed(clientId, true);
    throw err;
  } finally {
    if (expectedGeneration === generation) markPending(clientId, false);
  }
}

export async function retryMessage(peerId: string, clientId: string): Promise<Message> {
  const local = (get(messagesByPeer)[peerId] ?? []).find((message) => message.clientId === clientId);
  if (!local) throw new Error('message_not_found');
  markFailed(clientId, false);
  markPending(clientId, true);
  const expectedGeneration = generation;
  const outgoingPeer = peerFor(peerId);
  const submittedDraft = getDraft(peerId);
  try {
    const sent = await sendMessageCall(peerId, clientId, local.text, attachmentsOf(local).map((item) => item.id));
    if (expectedGeneration !== generation) throw new Error('session_changed');
    if (getDraft(peerId) === submittedDraft && submittedDraft.trim() === sent.text.trim()) setDraft(peerId, '');
    replaceLocalMessage(clientId, sent);
    ensureConversation(peerId, sent, outgoingPeer);
    updateConversation(peerId, (conversation) => ({ ...conversation, lastMessage: sent }));
    return sent;
  } catch (err) {
    if (expectedGeneration === generation) markFailed(clientId, true);
    throw err;
  } finally {
    if (expectedGeneration === generation) markPending(clientId, false);
  }
}

export async function editMessage(peerId: string, messageId: string, text: string): Promise<void> {
  const value = text.trim();
  const hasAttachments = attachmentsOf((get(messagesByPeer)[peerId] ?? []).find((item) => item.id === messageId)).length > 0;
  if (!value && !hasAttachments) throw new Error('message_empty');
  if (Array.from(value).length > 2000) throw new Error('message_too_long');
  const expectedGeneration = generation;
  const sent = await editMessageCall(peerId, messageId, value);
  if (expectedGeneration !== generation) return;
  setMessage(peerId, sent);
  editingMessageId.set(null);
}

export async function toggleReaction(peerId: string, message: Message, emoji: ReactionKey): Promise<void> {
  const ownId = get(currentUser)?.id;
  const expectedGeneration = generation;
  if (!ownId || message.id.startsWith('local:')) return;
  const key = `${peerId}:${message.id}:${emoji}`;
  const latest = get(messagesByPeer)[peerId]?.find((item) => item.id === message.id) ?? message;
  const change = reactionChanges.get(key) ?? {
    mine: latest.reactions.some((reaction) => reaction.emoji === emoji && reaction.userIds.includes(ownId)),
    tail: Promise.resolve(),
  };
  const remove = change.mine;
  change.mine = !remove;
  // Remember each click's intent and serialize writes, including clicks made
  // before the rendered message or an earlier request has caught up.
  const operation = change.tail.catch(() => undefined).then(async () => {
    if (expectedGeneration !== generation) return;
    if (remove) await unreactMessageCall(peerId, message.id, emoji);
    else await reactMessageCall(peerId, message.id, emoji);
  });
  change.tail = operation;
  reactionChanges.set(key, change);
  try {
    await operation;
  } catch (err) {
    console.warn('messaging reaction failed', err);
    throw err;
  } finally {
    if (expectedGeneration === generation && change.tail === operation) {
      // Keep the intent until the refreshed message reaches the UI.
      await loadMessages(peerId).catch(() => undefined);
      if (reactionChanges.get(key) === change && change.tail === operation) reactionChanges.delete(key);
    }
  }
}

export async function setTyping(peerId: string, value: boolean): Promise<void> {
  const previous = outgoingTyping.get(peerId);
  if (value) {
    const now = Date.now();
    if (previous && now - previous.sentAt < TYPING_THROTTLE_MS) return;
    outgoingTyping.set(peerId, { sentAt: now, active: true });
  } else {
    // Clearing the draft, sending and closing can all stop the same burst.
    if (!previous?.active) return;
    previous.active = false;
  }
  await typingCall(peerId, value).catch(() => undefined);
}

function showChatToast(peer: ChatPeer, message: Message): void {
  const id = ++toastId;
  chatToast.set({ id, peer, message });
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => chatToast.update((current) => (current?.id === id ? null : current)), 5000);
}

async function incomingMessage(peerId: string, message: Message, expectedGeneration: number): Promise<void> {
  const ownId = get(currentUser)?.id;
  if (!ownId || !isMessageAlive(message)) return;
  if (message.senderId === ownId) {
    if (expectedGeneration !== generation) return;
    let peer = peerFor(peerId);
    if (!peer) {
      await reloadConversations(expectedGeneration);
      peer = peerFor(peerId);
    }
    if (expectedGeneration !== generation || !peer) return;
    setMessage(peerId, message);
    ensureConversation(peerId, message, peer);
    updateConversation(peerId, (conversation) => ({ ...conversation, lastMessage: message }));
    return;
  }
  const knownBeforeReload = !!peerFor(peerId);
  const peer = peerFor(peerId);
  if (!peer) {
    await reloadConversations();
  }
  const resolved = peerFor(peerId);
  if (!resolved || expectedGeneration !== generation) return;
  const existingMessages = get(messagesByPeer)[peerId] ?? [];
  if (existingMessages.some((item) => item.id === message.id || item.clientId === message.clientId)) return;
  setMessage(peerId, message);
  ensureConversation(peerId, message, resolved);
  const visible = visibleOpenPeer(peerId);
  if (visible) {
    void markPeerRead(peerId);
    return;
  }
  const unreadIds = unreadMessageIds.get(peerId) ?? new Set<string>();
  unreadIds.add(message.id);
  unreadMessageIds.set(peerId, unreadIds);
  updateConversation(peerId, (conversation) => ({
    ...conversation,
    lastMessage: message,
    unread: knownBeforeReload ? conversation.unread + 1 : conversation.unread,
  }));
  if (passive) return;
  if (get(presenceStatus) === 'busy') return;
  const notifyKey = message.id || message.clientId;
  if (notifyIds.has(notifyKey)) return;
  notifyIds.add(notifyKey);
  const popupShown = await notify(peerId, resolved.displayName || resolved.username, messagePreview(message)).catch(() => false);
  if (expectedGeneration !== generation || get(currentUser)?.id !== ownId) return;
  if (!popupShown) showChatToast(resolved, message);
}

async function handleEvent(event: ChatEvent): Promise<void> {
  if (!event || !authKey || event.ownerId !== authKey) return;
  const expectedGeneration = generation;
  if (event.kind === 'connection') {
    chatConnected.set(event.connected !== false);
    return;
  }
  if (event.kind === 'message' && event.message) {
    await incomingMessage(event.peerId, event.message, expectedGeneration);
    return;
  }
  if (event.kind === 'typing') {
    handleTyping(event.peerId, event.typing === true);
    return;
  }
  if (event.kind === 'sync') {
    await reloadConversations(expectedGeneration);
    if (expectedGeneration !== generation) return;
    const peer = get(activePeer);
    if (peer) await loadMessages(peer.id).catch(() => undefined);
    return;
  }
  if (event.kind === 'read') {
    // The server only notifies the reader's sessions. Receipts can lower an unread
    // count on another device, but never change the history or add unread items.
    const conversation = get(conversations).find((item) => item.peer.id === event.peerId);
    if (conversation?.unread !== 0) await reloadConversations(expectedGeneration);
    return;
  }
  if (event.kind === 'updated') {
    if (event.message) setMessage(event.peerId, event.message);
    await reloadConversations(expectedGeneration);
    if (expectedGeneration !== generation) return;
    const peer = get(activePeer);
    if (peer && peer.id === event.peerId) await loadMessages(peer.id).catch(() => undefined);
  }
}

function stopStream() {
  streamStops = streamStops.then(() => stop()).catch((err) => console.warn('messaging stop failed', err));
}

function setSession(nextKey: string): void {
  if (nextKey === authKey) return;
  // Revoke access and pending sends immediately. Only stream operations wait on the queue.
  resetSession(nextKey);
  resetPanel();
  const expectedGeneration = generation;
  if (!nextKey) {
    chatConnected.set(false);
    if (!passive) stopStream();
    return;
  }
  // Stop can cancel a pending Start in Go. A new Start waits only for outstanding stops.
  void streamStops.then(() => runSession(expectedGeneration));
}

function resetSession(nextKey: string) {
  authKey = nextKey;
  generation += 1;
  clearTimeout(toastTimer);
  outgoingTyping.clear();
  if (startRetryTimer) {
    clearTimeout(startRetryTimer);
    startRetryTimer = null;
  }
  notifyIds = new Set();
  unreadMessageIds = new Map();
  readThrough.clear();
  knownPeers = new Map();
  loadingMorePeer = '';
  chatLoading.set(false);
  chatLoadingMore.set(false);
  for (const peerId of typingTimers.keys()) clearTyping(peerId);
  messagesByPeer.set({});
  messageRevisions = new Map();
  messageLoad = new Map();
  reactionChanges = new Map();
  nextByPeer.set({});
  conversations.set([]);
  canSendByPeer.set({});
  chatHistoryError.set('');
  chatConversationsError.set('');
  chatToast.set(null);
  pendingMessages.set(new Set());
  failedMessages.set(new Set());
  chatTyping.set({});
  editingMessageId.set(null);
  attachmentDrafts.set({});
  sendTokens = new Map();
  chatSends.set({});
  chatSent.set(null);
  chatErrors.set({});
}

async function runSession(expectedGeneration: number): Promise<void> {
  if (expectedGeneration !== generation) return;
  if (!passive) {
    try {
      await start();
      if (expectedGeneration !== generation) return;
    } catch (err) {
      if (expectedGeneration !== generation) return;
      chatConnected.set(false);
      console.warn('messaging start failed', err);
      scheduleStartRetry(expectedGeneration);
      return;
    }
  }
  chatConnected.set(true);
  void reloadConversations(expectedGeneration);
}

export async function retryMessaging(): Promise<void> {
  const expectedGeneration = generation;
  if (!authKey || get(authState) !== 'authenticated' || get(needsSocialConsent)) return;
  try {
    await start();
    if (expectedGeneration !== generation) return;
    chatConnected.set(true);
    await reloadConversations(expectedGeneration);
    if (expectedGeneration !== generation) return;
    const peer = get(activePeer);
    if (peer) await loadMessages(peer.id).catch(() => undefined);
  } catch (err) {
    if (expectedGeneration !== generation || !authKey) return;
    chatConnected.set(false);
    console.warn('messaging retry failed', err);
    scheduleStartRetry(expectedGeneration);
  }
}

function listenChatEvents() {
  if (!inWails) return () => {};
  const offEvent = on(AppEvents.ChatEvent, (event) => {
    const { kind, message } = event.data;
    switch (kind) {
      case 'sync':
      case 'message':
      case 'updated':
      case 'read':
      case 'typing':
      case 'connection':
        void handleEvent({ ...event.data, kind, message: message ? normalizeMessage(message) : undefined });
    }
  });
  const offOpen = on(AppEvents.ChatOpen, (event) => {
    const data = event.data;
    if (!data || !authKey || data.ownerId !== authKey || !data.peerId) return;
    openChatById(data.peerId);
  });
  return () => {
    offEvent();
    offOpen();
  };
}

export function initMessaging(options: { passive?: boolean } = {}) {
  if (started) return () => {};
  started = true;
  const { track, dispose } = subscriptions();
  passive = options.passive === true;
  if (!passive) {
    const expiry = setInterval(pruneExpired, 1000);
    const refresh = setInterval(() => {
      if (authKey) void reloadConversations(generation);
    }, 60000);
    track(() => clearInterval(expiry));
    track(() => clearInterval(refresh));
  }
  track(listenChatEvents());
  const kick = () => {
    const allowed = get(authState) === 'authenticated' && !get(needsSocialConsent);
    setSession(allowed ? get(currentUser)?.id ?? '' : '');
  };
  track(authState.subscribe(kick));
  track(currentUser.subscribe(kick));
  track(needsSocialConsent.subscribe(kick));
  track(() => {
    const ownsStream = !passive && !!authKey;
    resetSession('');
    resetPanel();
    chatConnected.set(false);
    // Only the main window owns the stream. A new start waits for its stop.
    if (ownsStream) stopStream();
    started = false;
  });
  return dispose;
}
