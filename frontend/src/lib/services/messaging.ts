import { get } from 'svelte/store';
import { Service as MessagingService, type Message as WireMessage } from '../../../bindings/typhon/internal/messaging';
import { locale } from '../i18n/locale';
import { desktopCall, desktopEffect, requireDesktop } from './bridge';
import type { FrameImage } from './account';

export interface ChatPeer {
  id: string;
  username: string;
  displayName: string;
  avatarUrl: string;
  avatarFrame?: string;
  frameColor?: string;
  frameImage?: FrameImage | null;
}

export interface Reaction {
  emoji: string;
  userIds: string[];
}

export interface Attachment {
  id: string;
  url: string;
  width: number;
  height: number;
  bytes: number;
}

export interface ChatImage {
  name: string;
  mime: string;
  bytes: number;
  encoded: string;
}

export interface Message {
  id: string;
  clientId: string;
  senderId: string;
  recipientId: string;
  text: string;
  createdAt: string;
  editedAt?: string | null;
  expiresAt: string;
  reactions: Reaction[];
  attachments?: Attachment[] | null;
}

export interface Conversation {
  peer: ChatPeer;
  lastMessage?: Message | null;
  unread: number;
  canSend: boolean;
}

export interface MessagePage {
  messages: Message[];
  next: string;
  canSend?: boolean;
}

export type ChatEventKind = 'sync' | 'message' | 'updated' | 'read' | 'typing' | 'connection';

export interface ChatEvent {
  ownerId: string;
  kind: ChatEventKind;
  peerId: string;
  message?: Message;
  typing?: boolean;
  connected?: boolean;
}

export const MAX_MESSAGE_LENGTH = 2000;
export const MAX_CHAT_IMAGE_BYTES = 8 * 1024 * 1024;
export const MAX_CHAT_ATTACHMENTS = 4;
export const CHAT_IMAGE_MIMES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif'] as const;
export const HISTORY_DAYS = 7;
export const REACTION_KEYS = ['fire', 'salute', 'heart', 'clap', 'skull', 'party', 'eyes', 'joy'] as const;
export type ReactionKey = (typeof REACTION_KEYS)[number];

export const REACTION_GLYPHS: Record<ReactionKey, string> = {
  fire: '🔥',
  salute: '🫡',
  heart: '❤️',
  clap: '👏',
  skull: '💀',
  party: '🎉',
  eyes: '👀',
  joy: '😂',
};

export function isMessageAlive(message: Message, now = Date.now()): boolean {
  const created = Date.parse(message.createdAt);
  const expires = Date.parse(message.expiresAt);
  const cutoff = now - HISTORY_DAYS * 24 * 60 * 60 * 1000;
  return (Number.isNaN(expires) ? (Number.isNaN(created) || created >= cutoff) : expires > now) &&
    (Number.isNaN(created) || created >= cutoff);
}

export function normalizeMessage(value: Message | WireMessage): Message {
  return {
    ...value,
    reactions: (value.reactions ?? []).map((reaction) => ({
      emoji: reaction.emoji,
      userIds: reaction.userIds ?? [],
    })),
    attachments: value.attachments ?? [],
  };
}

const unavailable = () => new Error('messaging_unavailable');

export function conversations(): Promise<Conversation[]> {
  return desktopCall(
    async () => {
      return (((await MessagingService.Conversations()) as unknown as Conversation[] | null) ?? []).map((conversation) => ({
        ...conversation,
        lastMessage: conversation.lastMessage ? normalizeMessage(conversation.lastMessage) : null,
      }));
    },
    async () => [],
  );
}

export function messages(peerId: string, before = ''): Promise<MessagePage> {
  return desktopCall(
    async () => {
      const page = (await MessagingService.Messages(peerId, before)) as unknown as Partial<MessagePage> | null;
      return {
        messages: (page?.messages ?? []).map(normalizeMessage),
        next: page?.next ?? '',
        canSend: page?.canSend,
      };
    },
    async () => ({ messages: [], next: '', canSend: false }),
  );
}

export async function send(peerId: string, clientId: string, text: string, attachmentIds: string[] = []): Promise<Message> {
  requireDesktop(unavailable);
  return (await MessagingService.Send(peerId, clientId, text, attachmentIds)) as unknown as Message;
}

export async function pickChatImages(): Promise<ChatImage[]> {
  requireDesktop(unavailable);
  const images = (await MessagingService.PickChatImages(get(locale))) as unknown as ChatImage[] | null;
  return (images ?? []).filter((image) => image.encoded !== '');
}

export async function uploadChatImage(encoded: string): Promise<Attachment> {
  requireDesktop(unavailable);
  return (await MessagingService.UploadChatImage(encoded)) as unknown as Attachment;
}

export async function edit(peerId: string, messageId: string, text: string): Promise<Message> {
  requireDesktop(unavailable);
  return (await MessagingService.Edit(peerId, messageId, text)) as unknown as Message;
}

export async function react(peerId: string, messageId: string, emoji: ReactionKey): Promise<void> {
  requireDesktop(unavailable);
  await MessagingService.React(peerId, messageId, emoji);
}

export async function unreact(peerId: string, messageId: string, emoji: ReactionKey): Promise<void> {
  requireDesktop(unavailable);
  await MessagingService.Unreact(peerId, messageId, emoji);
}

export function read(peerId: string, messageId: string): Promise<void> {
  return desktopEffect(() => MessagingService.Read(peerId, messageId));
}

export function typing(peerId: string, value: boolean): Promise<void> {
  return desktopEffect(() => MessagingService.Typing(peerId, value));
}

export function start(): Promise<void> {
  return desktopEffect(() => MessagingService.Start());
}

export function stop(): Promise<void> {
  return desktopEffect(() => MessagingService.Stop());
}

export function notify(peerId: string, title: string, body: string): Promise<boolean> {
  return desktopCall(async () => Boolean(await MessagingService.Notify(peerId, title, body)), async () => false);
}
