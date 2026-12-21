import { Service as SupportService } from '../../../bindings/typhon/internal/support';
import type { Limits, Message, Ticket } from '../../../bindings/typhon/internal/support';
import { errorCode } from '../i18n';
import { AccountError, toAccountError } from './account';
import { desktopCall, requireDesktop } from './bridge';

export type { Limits, Message, Ticket };

export const SUPPORT_TOPICS = ['install', 'launch', 'account', 'launcher', 'other'] as const;
export type SupportTopic = (typeof SUPPORT_TOPICS)[number];

export const SUPPORT_STATUSES = ['open', 'waiting_user', 'resolved'] as const;
export type SupportStatus = (typeof SUPPORT_STATUSES)[number];

export interface TicketPage {
  tickets: Ticket[];
  next: string;
}

export interface TicketThread {
  ticket: Ticket;
  messages: Message[];
}

export interface NewTicket {
  topic: SupportTopic;
  subject: string;
  body: string;
  gameIgdbId: number | null;
  attachLogs: boolean;
}

const unauthenticated = () => new AccountError('unauthenticated');

function failure(err: unknown): unknown {
  return errorCode(err) ? err : toAccountError(err);
}

export function emptyTicketPage(): TicketPage {
  return { tickets: [], next: '' };
}

export async function ticketLimits(): Promise<Limits> {
  requireDesktop(unauthenticated);
  try {
    return await SupportService.Limits();
  } catch (err) {
    throw failure(err);
  }
}

export function listTickets(cursor = ''): Promise<TicketPage> {
  return desktopCall(
    async () => {
      try {
        const page = await SupportService.List(cursor);
        return { tickets: page?.tickets ?? [], next: page?.next ?? '' };
      } catch (err) {
        throw failure(err);
      }
    },
    async () => emptyTicketPage(),
  );
}

export async function getTicket(number: number): Promise<TicketThread> {
  requireDesktop(unauthenticated);
  try {
    const detail = await SupportService.Get(number);
    return { ticket: detail.ticket, messages: detail.messages ?? [] };
  } catch (err) {
    throw failure(err);
  }
}

export async function createTicket(input: NewTicket): Promise<Ticket> {
  requireDesktop(unauthenticated);
  try {
    return await SupportService.Create(input);
  } catch (err) {
    throw failure(err);
  }
}

export async function replyTicket(number: number, body: string, attachLogs: boolean): Promise<Message> {
  requireDesktop(unauthenticated);
  try {
    return await SupportService.Reply(number, body, attachLogs);
  } catch (err) {
    throw failure(err);
  }
}

export async function resolveTicket(number: number): Promise<Ticket> {
  requireDesktop(unauthenticated);
  try {
    return await SupportService.Resolve(number);
  } catch (err) {
    throw failure(err);
  }
}

export function unreadTickets(): Promise<number> {
  return desktopCall(
    async () => {
      try {
        return await SupportService.Unread();
      } catch (err) {
        throw failure(err);
      }
    },
    async () => 0,
  );
}
