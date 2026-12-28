import { derived, get, readonly, writable } from 'svelte/store';
import { resetHistory } from './router';
import {
  AccountError,
  bootstrapSession,
  onSessionRejected,
  deleteAccount as requestAccountDeletion,
  fetchCurrentUser,
  continueAsGuest,
  login,
  logout,
  pickAvatar,
  register,
  removeAvatar,
  updateProfile,
  uploadAvatar,
  type CurrentUser,
  type LoginInput,
  type ProfilePatch,
  type RegisterInput,
} from '../services/account';
import type { CropRect } from '../utils/crop';

export type AuthState = 'bootstrapping' | 'authenticated' | 'unauthenticated' | 'unavailable' | 'guest' | 'offline';
export type AuthView = 'login' | 'register';

export const currentUser = writable<CurrentUser | null>(null);
export const authState = writable<AuthState>('bootstrapping');
export const authReason = writable('');
export const authView = writable<AuthView>('login');
export const savingProfile = writable(false);
export const pickingAvatar = writable(false);
export const uploadingAvatar = writable(false);
export const removingAvatar = writable(false);
export const isOffline = derived(authState, (state) => state === 'offline');

// An out-of-reach sign-in asked again passes through 'bootstrapping' too, but the screen that holds
// Retry must stay under the player's focus: the splash is for a check nobody asked for by hand.
const retryingBootstrap = writable(false);
export const bootSplash = derived([authState, retryingBootstrap], ([state, retrying]) => state === 'bootstrapping' && !retrying);

// Profile edits keep the session. Signing out and back in can bring the
// very same user id, but no answer from the old session belongs to it.
let session = 0;
const generation = writable(session);
export const userSession = readonly(generation);
let owner: string | undefined;

function changeSession() {
  generation.set(++session);
  savingProfile.set(false);
  pickingAvatar.set(false);
  uploadingAvatar.set(false);
  removingAvatar.set(false);
}

currentUser.subscribe((user) => {
  if (owner !== user?.id) {
    owner = user?.id;
    changeSession();
  }
});

let bootstrapping: Promise<void> | null = null;

let authWindow: symbol | undefined;

function bootstrap(): Promise<void> {
  if (bootstrapping) return bootstrapping;
  const request = runBootstrap().finally(() => {
    if (bootstrapping === request) bootstrapping = null;
  });
  bootstrapping = request;
  return request;
}

async function checkRejection(windowId: symbol) {
  // An older bootstrap may still be completing. Only act on the session
  // that is in view when we recheck the credential.
  if (bootstrapping) await bootstrapping;
  if (authWindow !== windowId || !owner) return;
  const started = session;
  try {
    const state = await bootstrapSession();
    if (authWindow === windowId && session === started && state.status === 'unauthenticated') {
      leaveSession();
    }
  } catch {
    // A failed probe does not establish that the current session ended.
  }
}

export async function initAuth(signal?: AbortSignal) {
  if (signal?.aborted) return () => {};
  if (authWindow) {
    await bootstrap();
    return () => {};
  }
  const windowId = Symbol();
  authWindow = windowId;
  const offRejected = onSessionRejected(() => void checkRejection(windowId));
  const off = authState.subscribe((state) => {
    if (state === 'offline') startReconnectLoop();
    else stopReconnectLoop();
  });
  function dispose() {
    if (authWindow !== windowId) return;
    signal?.removeEventListener('abort', dispose);
    offRejected();
    off();
    stopReconnectLoop();
    authWindow = undefined;
    bootstrapping = null;
  }
  signal?.addEventListener('abort', dispose);
  await bootstrap();
  return dispose;
}

export function retryBootstrap(): Promise<void> {
  if (bootstrapping) return bootstrapping;
  if (get(authState) === 'offline') {
    reconnectAttempt = 0;
    return performReconnectAttempt();
  }
  retryingBootstrap.set(true);
  authState.set('bootstrapping');
  return bootstrap().finally(() => retryingBootstrap.set(false));
}

async function runBootstrap(): Promise<void> {
  const started = session;
  const windowId = authWindow;
  try {
    const state = await bootstrapSession();
    if (session !== started || windowId !== authWindow) return;
    if (state.status === 'authenticated') {
      currentUser.set(state.user);
      authReason.set('');
      authState.set('authenticated');
      return;
    }
    if (state.status === 'offline') {
      currentUser.set(state.user);
      authReason.set(state.reason);
      authState.set('offline');
      return;
    }
    currentUser.set(null);
    authReason.set(state.reason);
    if (state.status === 'unavailable' || state.status === 'guest') {
      authState.set(state.status);
      return;
    }
    authState.set('unauthenticated');
  } catch (err) {
    if (session !== started || windowId !== authWindow) return;
    currentUser.set(null);
    authReason.set(err instanceof AccountError ? err.code : 'server_error');
    authState.set('unavailable');
  }
}

const RECONNECT_DELAYS_MS = [15000, 30000, 60000];

let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
let reconnectAttempt = 0;
let onlineListenerAttached = false;

function nextReconnectDelay(): number {
  const delay = RECONNECT_DELAYS_MS[Math.min(reconnectAttempt, RECONNECT_DELAYS_MS.length - 1)];
  reconnectAttempt += 1;
  return delay;
}

function clearReconnectTimer(): void {
  if (reconnectTimer !== null) {
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
}

function scheduleReconnect(): void {
  clearReconnectTimer();
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null;
    void performReconnectAttempt();
  }, nextReconnectDelay());
}

async function performReconnectAttempt(): Promise<void> {
  if (get(authState) !== 'offline') return;
  clearReconnectTimer();
  const windowId = authWindow;
  await bootstrap();
  // The timer and an online event can share one bootstrap. Advance its backoff only once.
  if (windowId === authWindow && reconnectTimer === null && get(authState) === 'offline') scheduleReconnect();
}

function onWindowOnline(): void {
  if (get(authState) !== 'offline') return;
  void performReconnectAttempt();
}

function startReconnectLoop(): void {
  reconnectAttempt = 0;
  if (!onlineListenerAttached) {
    window.addEventListener('online', onWindowOnline);
    onlineListenerAttached = true;
  }
  scheduleReconnect();
}

function stopReconnectLoop(): void {
  clearReconnectTimer();
  reconnectAttempt = 0;
  if (onlineListenerAttached) {
    window.removeEventListener('online', onWindowOnline);
    onlineListenerAttached = false;
  }
}

export async function enterAsGuest(): Promise<void> {
  const started = session;
  await continueAsGuest();
  if (session !== started) return;
  if (!owner) changeSession();
  currentUser.set(null);
  authReason.set('');
  resetHistory();
  authState.set('guest');
}

async function endSession(view: AuthView): Promise<void> {
  const started = session;
  try {
    await logout();
  } finally {
    if (session === started) leaveSession(view);
  }
}

export function leaveGuest(view: AuthView = 'login'): Promise<void> {
  return endSession(view);
}

function acceptSession(user: CurrentUser) {
  if (user.id === owner) changeSession();
  currentUser.set(user);
  authReason.set('');
  resetHistory();
  authState.set('authenticated');
}

export async function signUp(input: RegisterInput): Promise<void> {
  acceptSession(await register(input));
}

export async function signIn(input: LoginInput): Promise<void> {
  acceptSession(await login(input));
}

export function signOut(): Promise<void> {
  return endSession('login');
}

const ACCOUNT_INTACT_CODES = new Set([
  'invalid_credentials',
  'bad_request',
  'unauthenticated',
  'rate_limited',
  'auth_busy',
  'network_error',
  'request_blocked',
  'launcher_outdated',
  'terms_required',
  'account_suspended',
  'credential_store_error',
]);

// A non-contract failure from the Go service arrives as server_error, whether the
// request failed or only the local cleanup after a successful delete did: the server is asked
// which. Any other code ended the session without saying what became of the account.
async function accountAfter(err: unknown): Promise<'intact' | 'deleted' | 'unknown'> {
  const code = err instanceof AccountError ? err.code : '';
  if (ACCOUNT_INTACT_CODES.has(code)) return 'intact';
  if (code !== 'server_error' && code !== 'internal') return 'unknown';
  try {
    await fetchCurrentUser();
    return 'intact';
  } catch (probe) {
    return probe instanceof AccountError && probe.code === 'unauthenticated' ? 'deleted' : 'intact';
  }
}

function leaveSession(view: AuthView = 'login') {
  if (!owner) changeSession();
  currentUser.set(null);
  authReason.set('');
  authView.set(view);
  resetHistory();
  authState.set('unauthenticated');
}

export async function deleteAccount(password: string): Promise<void> {
  const started = session;
  try {
    await requestAccountDeletion(password);
  } catch (err) {
    if (session !== started) throw err;
    const account = await accountAfter(err);
    if (session !== started || account === 'intact') throw err;
    leaveSession();
    // The account is gone and only this computer's cleanup failed: for the player the deletion landed.
    if (account === 'deleted') return;
    throw err;
  }
  if (session === started) leaveSession();
}

function onUnauthenticated(err: unknown) {
  if (err instanceof AccountError && err.code === 'unauthenticated') leaveSession();
}

/** Runs the signed-out path for a call that found the session gone. */
export function handleSessionLost() {
  onUnauthenticated(new AccountError('unauthenticated'));
}

// A write to the signed-in user lands only for the account that sent it: an answer that arrives
// after a sign-out or under another account is refused as a lost session, and only the sender's own
// failure may sign the session out.
async function writeUser(send: () => Promise<CurrentUser>): Promise<void> {
  const started = session;
  try {
    const updated = await send();
    if (session !== started) throw new AccountError('unauthenticated');
    currentUser.set(updated);
  } catch (err) {
    if (session === started) onUnauthenticated(err);
    throw err;
  }
}

export async function saveProfile(patch: ProfilePatch): Promise<boolean> {
  if (get(savingProfile)) return false;
  const started = session;
  savingProfile.set(true);
  try {
    await writeUser(() => updateProfile(patch));
    return true;
  } finally {
    if (session === started) savingProfile.set(false);
  }
}

export async function chooseAvatar(): Promise<string> {
  if (get(pickingAvatar)) return '';
  const started = session;
  pickingAvatar.set(true);
  try {
    const image = await pickAvatar();
    if (session !== started || !image.data || !image.mime) return '';
    return `data:${image.mime};base64,${image.data}`;
  } catch (err) {
    if (session === started) onUnauthenticated(err);
    throw err;
  } finally {
    if (session === started) pickingAvatar.set(false);
  }
}

export async function saveAvatar(encoded: string, crop: CropRect): Promise<void> {
  if (!encoded) throw new AccountError('invalid_avatar');
  if (get(uploadingAvatar)) return;
  const started = session;
  uploadingAvatar.set(true);
  try {
    await writeUser(() => uploadAvatar(encoded, crop));
  } finally {
    if (session === started) uploadingAvatar.set(false);
  }
}

export async function deleteAvatar(): Promise<void> {
  if (get(removingAvatar)) return;
  const started = session;
  removingAvatar.set(true);
  try {
    await writeUser(() => removeAvatar());
  } finally {
    if (session === started) removingAvatar.set(false);
  }
}
