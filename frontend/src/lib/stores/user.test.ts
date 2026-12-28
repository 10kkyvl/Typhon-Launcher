import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import type { ProfileSettings } from '../services/account';

const rejection = vi.hoisted(() => ({
  fire: undefined as (() => void) | undefined,
  off: vi.fn(),
}));

vi.mock('../services/account', () => {
  class AccountError extends Error {
    code: string;
    field: string;
    constructor(code: string, field = '') {
      super(code);
      this.name = 'AccountError';
      this.code = code;
      this.field = field;
    }
  }
  return {
    AccountError,
    bootstrapSession: vi.fn(),
    onSessionRejected: (handler: () => void) => {
      rejection.fire = handler;
      return rejection.off;
    },
    continueAsGuest: vi.fn(),
    register: vi.fn(),
    login: vi.fn(),
    logout: vi.fn(),
    fetchCurrentUser: vi.fn(),
    updateProfile: vi.fn(),
    pickAvatar: vi.fn(),
    uploadAvatar: vi.fn(),
    removeAvatar: vi.fn(),
    deleteAccount: vi.fn(),
  };
});

const DEFAULT_PROFILE: ProfileSettings = {
  visibility: 'friends',
  showOnline: true,
  showPlaying: true,
  showPlaytime: true,
  showLibrary: true,
  showActivity: true,
  showStats: true,
  showcase: ['favorites'],
};

function makeUser(overrides: Partial<Record<string, unknown>> = {}) {
  return {
    id: 'u1',
    username: 'egor',
    displayName: 'Egor',
    email: 'egor@example.com',
    avatarUrl: '',
    bio: '',
    profile: DEFAULT_PROFILE,
    createdAt: '2024-01-01T00:00:00Z',
    ...overrides,
  };
}

function emptyUser() {
  return {
    id: '',
    username: '',
    displayName: '',
    email: '',
    avatarUrl: '',
    bio: '',
    profile: DEFAULT_PROFILE,
    createdAt: '',
  };
}

async function loadModules() {
  vi.resetModules();
  const accountMock = await import('../services/account');
  const userStore = await import('./user');
  const router = await import('./router');
  return { accountMock, userStore, router };
}

beforeEach(() => {
  vi.clearAllMocks();
  rejection.fire = undefined;
});

describe('session rejected by another service', () => {
  async function signedIn() {
    const m = await loadModules();
    vi.mocked(m.accountMock.bootstrapSession).mockResolvedValue({
      status: 'authenticated', user: makeUser(), reason: '',
    } as never);
    const controller = new AbortController();
    await m.userStore.initAuth(controller.signal);
    expect(rejection.fire).toBeTypeOf('function');
    return { ...m, controller };
  }

  it('opens login once and clears the profile without logging out a replacement session', async () => {
    const { accountMock, userStore, controller } = await signedIn();
    userStore.authView.set('register');
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({ status: 'unauthenticated' } as never);
    rejection.fire?.();
    await vi.waitFor(() => expect(get(userStore.authState)).toBe('unauthenticated'));
    const generation = get(userStore.userSession);
    rejection.fire?.();
    await Promise.resolve();
    expect(get(userStore.currentUser)).toBeNull();
    expect(get(userStore.authView)).toBe('login');
    expect(get(userStore.userSession)).toBe(generation);
    expect(accountMock.logout).not.toHaveBeenCalled();
    controller.abort();
    expect(rejection.off).toHaveBeenCalledOnce();
  });

  it('ignores an old notification when the current credential is already valid', async () => {
    const { userStore, controller } = await signedIn();
    const generation = get(userStore.userSession);
    rejection.fire?.();
    await Promise.resolve();
    expect(get(userStore.userSession)).toBe(generation);
    expect(get(userStore.authState)).toBe('authenticated');
    controller.abort();
  });

  it('does not sign out on a failed recheck', async () => {
    const { userStore, accountMock, controller } = await signedIn();
    vi.mocked(accountMock.bootstrapSession).mockRejectedValueOnce(new accountMock.AccountError('network_error'));
    rejection.fire?.();
    await Promise.resolve();
    await Promise.resolve();
    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.currentUser)?.id).toBe('u1');
    controller.abort();
  });

  it('rechecks after a stale profile arrives during startup', async () => {
    const { userStore, accountMock } = await loadModules();
    let finish!: () => void;
    vi.mocked(accountMock.bootstrapSession)
      .mockImplementationOnce(() => new Promise((resolve) => {
        finish = () => resolve({ status: 'authenticated', user: makeUser() } as never);
      }))
      .mockResolvedValue({ status: 'unauthenticated' } as never);
    const starting = userStore.initAuth();
    rejection.fire?.();
    finish();
    const dispose = await starting;
    await vi.waitFor(() => expect(get(userStore.authState)).toBe('unauthenticated'));
    expect(get(userStore.currentUser)).toBeNull();
    dispose();
  });

  it.each(['relogin', 'abort'])('discards a late signed-out result after %s', async (action) => {
    const { accountMock, userStore, controller } = await signedIn();
    let finish!: () => void;
    vi.mocked(accountMock.bootstrapSession).mockImplementationOnce(() => new Promise((resolve) => {
      finish = () => resolve({ status: 'unauthenticated' } as never);
    }));
    rejection.fire?.();
    await vi.waitFor(() => expect(finish).toBeTypeOf('function'));
    if (action === 'relogin') {
      vi.mocked(accountMock.login).mockResolvedValue(makeUser() as never);
      await userStore.signIn({ emailOrUsername: 'user@example.com', password: 'test' });
    } else {
      controller.abort();
    }
    finish();
    await Promise.resolve();
    await Promise.resolve();
    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.currentUser)?.id).toBe('u1');
    controller.abort();
  });
});

describe('initAuth', () => {
  it('starts in the bootstrapping state so no auth screen flashes', async () => {
    const { accountMock, userStore } = await loadModules();
    let resolve!: (value: unknown) => void;
    vi.mocked(accountMock.bootstrapSession).mockReturnValue(
      new Promise((r) => {
        resolve = r as (value: unknown) => void;
      }) as never,
    );

    expect(get(userStore.authState)).toBe('bootstrapping');

    const pending = userStore.initAuth();
    expect(get(userStore.authState)).toBe('bootstrapping');

    resolve({ status: 'unauthenticated', user: emptyUser(), reason: '' });
    await pending;

    expect(get(userStore.authState)).toBe('unauthenticated');
  });

  it('authenticates from a restored session', async () => {
    const { accountMock, userStore } = await loadModules();
    const user = makeUser();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'authenticated',
      user,
      reason: '',
    } as never);

    await userStore.initAuth();

    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.currentUser)).toEqual(user);
  });

  it('bootstraps only once when called twice', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'unauthenticated',
      user: emptyUser(),
      reason: '',
    } as never);

    await Promise.all([userStore.initAuth(), userStore.initAuth()]);

    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(1);
  });

  it('keeps the user out of the app but does not authenticate when the backend is unreachable', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'unavailable',
      user: emptyUser(),
      reason: 'network_error',
    } as never);

    await userStore.initAuth();

    expect(get(userStore.authState)).toBe('unavailable');
    expect(get(userStore.authReason)).toBe('network_error');
    expect(get(userStore.currentUser)).toBeNull();
  });

  it('treats a thrown error as unavailable rather than as a logout', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockRejectedValue(new accountMock.AccountError('network_error'));

    await userStore.initAuth();

    expect(get(userStore.authState)).toBe('unavailable');
    expect(get(userStore.authReason)).toBe('network_error');
  });

  it('retryBootstrap runs another bootstrap after a failure', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValueOnce({
      status: 'unavailable',
      user: emptyUser(),
      reason: 'network_error',
    } as never);
    await userStore.initAuth();

    const user = makeUser();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValueOnce({
      status: 'authenticated',
      user,
      reason: '',
    } as never);
    await userStore.retryBootstrap();

    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);
    expect(get(userStore.authState)).toBe('authenticated');
  });
});

describe('the boot splash', () => {
  it('covers the first sign-in check', async () => {
    const { accountMock, userStore } = await loadModules();
    let answer!: (state: unknown) => void;
    vi.mocked(accountMock.bootstrapSession).mockReturnValue(new Promise((resolve) => (answer = resolve)) as never);

    const started = userStore.initAuth();
    expect(get(userStore.bootSplash)).toBe(true);

    answer({ status: 'unavailable', user: emptyUser(), reason: 'network_error' });
    await started;
    expect(get(userStore.bootSplash)).toBe(false);
  });

  it('does not come back while an out-of-reach sign-in is asked again: the screen with Retry stays', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValueOnce({ status: 'unavailable', user: emptyUser(), reason: 'network_error' } as never);
    await userStore.initAuth();
    let answer!: (state: unknown) => void;
    vi.mocked(accountMock.bootstrapSession).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)) as never);

    const retried = userStore.retryBootstrap();
    expect(get(userStore.authState)).toBe('bootstrapping');
    expect(get(userStore.bootSplash)).toBe(false);

    answer({ status: 'unavailable', user: emptyUser(), reason: 'network_error' });
    await retried;
    expect(get(userStore.authState)).toBe('unavailable');
    expect(get(userStore.bootSplash)).toBe(false);

    // The next cold check after that (a sign-out and a fresh start) is covered again.
    let again!: (state: unknown) => void;
    vi.mocked(accountMock.bootstrapSession).mockReturnValueOnce(new Promise((resolve) => (again = resolve)) as never);
    userStore.authState.set('bootstrapping');
    const cold = userStore.initAuth();
    expect(get(userStore.bootSplash)).toBe(true);
    again({ status: 'unauthenticated', user: emptyUser(), reason: '' });
    await cold;
  });
});

describe('guest mode', () => {
  it('enters the app as a guest without touching the profile', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.continueAsGuest).mockResolvedValue(undefined);

    await userStore.enterAsGuest();

    expect(get(userStore.authState)).toBe('guest');
    expect(get(userStore.currentUser)).toBeNull();
    expect(accountMock.fetchCurrentUser).not.toHaveBeenCalled();
  });

  it('restores guest mode on the next bootstrap', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'guest',
      user: emptyUser(),
      reason: '',
    } as never);

    await userStore.initAuth();

    expect(get(userStore.authState)).toBe('guest');
    expect(get(userStore.currentUser)).toBeNull();
  });

  it('leaving guest mode clears it through the backend and opens the chosen view', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.continueAsGuest).mockResolvedValue(undefined);
    await userStore.enterAsGuest();

    vi.mocked(accountMock.logout).mockResolvedValue(undefined);
    await userStore.leaveGuest('register');

    expect(accountMock.logout).toHaveBeenCalledTimes(1);
    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.authView)).toBe('register');
  });

  it('keeps guest mode when the marker cannot be written', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'unauthenticated',
      user: emptyUser(),
      reason: '',
    } as never);
    await userStore.initAuth();

    vi.mocked(accountMock.continueAsGuest).mockRejectedValue(new accountMock.AccountError('server_error'));

    await expect(userStore.enterAsGuest()).rejects.toMatchObject({ code: 'server_error' });
    expect(get(userStore.authState)).toBe('unauthenticated');
  });
});

describe('signUp and signIn', () => {
  it('enters the app right after registration without a second login', async () => {
    const { accountMock, userStore } = await loadModules();
    const user = makeUser();
    vi.mocked(accountMock.register).mockResolvedValue(user);

    await userStore.signUp({
      email: 'egor@example.com',
      username: 'egor',
      displayName: 'Egor',
      password: 'password',
    });

    expect(accountMock.login).not.toHaveBeenCalled();
    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.currentUser)).toEqual(user);
  });

  it('enters the app after login and lands on the library route', async () => {
    const { accountMock, userStore, router } = await loadModules();
    router.navigate('settings');
    vi.mocked(accountMock.login).mockResolvedValue(makeUser());

    await userStore.signIn({ emailOrUsername: 'egor', password: 'password' });

    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(router.route).name).toBe('library');
  });

  it('leaves the state unauthenticated and rethrows when credentials are wrong', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue({
      status: 'unauthenticated',
      user: emptyUser(),
      reason: '',
    } as never);
    await userStore.initAuth();

    vi.mocked(accountMock.login).mockRejectedValue(new accountMock.AccountError('invalid_credentials'));

    await expect(userStore.signIn({ emailOrUsername: 'egor', password: 'nope' })).rejects.toMatchObject({
      code: 'invalid_credentials',
    });
    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
  });
});

describe('signOut', () => {
  it('clears the user and returns to the login view', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.register).mockResolvedValue(makeUser());
    await userStore.signUp({
      email: 'egor@example.com',
      username: 'egor',
      displayName: 'Egor',
      password: 'password',
    });

    vi.mocked(accountMock.logout).mockResolvedValue(undefined);
    await userStore.signOut();

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
    expect(get(userStore.authView)).toBe('login');
  });

  it('still signs the user out locally when the revoke call fails', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.register).mockResolvedValue(makeUser());
    await userStore.signUp({
      email: 'egor@example.com',
      username: 'egor',
      displayName: 'Egor',
      password: 'password',
    });

    vi.mocked(accountMock.logout).mockRejectedValue(new accountMock.AccountError('network_error'));
    await expect(userStore.signOut()).rejects.toMatchObject({ code: 'network_error' });

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
  });
});

describe('deleteAccount', () => {
  async function signedIn() {
    const mods = await loadModules();
    vi.mocked(mods.accountMock.register).mockResolvedValue(makeUser());
    await mods.userStore.signUp({ email: 'egor@example.com', username: 'egor', displayName: 'Egor', password: 'password' });
    return mods;
  }

  it('keeps the replacement session when deletion finishes after a new login', async () => {
    const { accountMock, userStore } = await signedIn();
    let finish!: () => void;
    vi.mocked(accountMock.deleteAccount).mockReturnValue(new Promise<void>((resolve) => { finish = resolve; }));
    const pending = userStore.deleteAccount('password');
    const next = makeUser({ id: 'u2', username: 'new' });
    vi.mocked(accountMock.login).mockResolvedValue(next);
    await userStore.signIn({ emailOrUsername: 'new', password: 'password' });
    finish();
    await pending;
    expect(get(userStore.currentUser)).toEqual(next);
    expect(get(userStore.authState)).toBe('authenticated');
  });

  it('signs the user out locally after the account is deleted', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockResolvedValue(undefined);

    await userStore.deleteAccount('password');

    expect(accountMock.deleteAccount).toHaveBeenCalledWith('password');
    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
    expect(get(userStore.authView)).toBe('login');
  });

  it('keeps the user signed in on a wrong password', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError('invalid_credentials'));

    await expect(userStore.deleteAccount('nope')).rejects.toMatchObject({ code: 'invalid_credentials' });

    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.currentUser)).not.toBeNull();
  });

  it('keeps the user signed in when the server is unreachable', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError('network_error'));

    await expect(userStore.deleteAccount('password')).rejects.toMatchObject({ code: 'network_error' });

    expect(get(userStore.authState)).toBe('authenticated');
  });

  it('signs out and rethrows when the failure code means the account is already gone', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError('sync_disabled'));

    await expect(userStore.deleteAccount('password')).rejects.toMatchObject({ code: 'sync_disabled' });

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
  });

  it('keeps the session when the request never reached the account', async () => {
    for (const code of ['request_blocked', 'launcher_outdated', 'terms_required', 'credential_store_error']) {
      const { accountMock, userStore } = await signedIn();
      vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError(code));

      await expect(userStore.deleteAccount('password')).rejects.toMatchObject({ code });

      expect(get(userStore.authState), code).toBe('authenticated');
      expect(accountMock.fetchCurrentUser).not.toHaveBeenCalled();
    }
  });

  it('takes the account as deleted when a generic failure leaves no session on the server', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError('server_error'));
    vi.mocked(accountMock.fetchCurrentUser).mockRejectedValue(new accountMock.AccountError('unauthenticated'));

    await expect(userStore.deleteAccount('password')).resolves.toBeUndefined();

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
  });

  it('keeps the user after a generic failure when the account still answers', async () => {
    const { accountMock, userStore } = await signedIn();
    vi.mocked(accountMock.deleteAccount).mockRejectedValue(new accountMock.AccountError('server_error'));
    vi.mocked(accountMock.fetchCurrentUser).mockResolvedValue(makeUser());

    await expect(userStore.deleteAccount('password')).rejects.toMatchObject({ code: 'server_error' });

    expect(get(userStore.authState)).toBe('authenticated');
  });
});

describe('saveProfile', () => {
  it('replaces currentUser with the server response on success', async () => {
    const { accountMock, userStore } = await loadModules();
    const updated = makeUser({ displayName: 'New Name' });
    vi.mocked(accountMock.updateProfile).mockResolvedValue(updated);

    await userStore.saveProfile({ displayName: 'New Name' });

    expect(get(userStore.currentUser)).toEqual(updated);
  });

  it('leaves currentUser untouched and rethrows AccountError on failure', async () => {
    const { accountMock, userStore } = await loadModules();
    const original = makeUser();
    userStore.currentUser.set(original);
    const err = new accountMock.AccountError('username_taken', 'username');
    vi.mocked(accountMock.updateProfile).mockRejectedValue(err);

    await expect(userStore.saveProfile({ username: 'taken' })).rejects.toMatchObject({
      code: 'username_taken',
    });

    expect(get(userStore.currentUser)).toEqual(original);
  });

  it('signs out when the session was rejected mid-session', async () => {
    const { accountMock, userStore } = await loadModules();
    userStore.currentUser.set(makeUser());
    userStore.authState.set('authenticated');
    vi.mocked(accountMock.updateProfile).mockRejectedValue(new accountMock.AccountError('unauthenticated'));

    await expect(userStore.saveProfile({ displayName: 'X' })).rejects.toMatchObject({
      code: 'unauthenticated',
    });

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
  });

  it('issues no second request while one is already in flight', async () => {
    const { accountMock, userStore } = await loadModules();
    let resolveFirst!: (value: ReturnType<typeof makeUser>) => void;
    const first = new Promise<ReturnType<typeof makeUser>>((resolve) => {
      resolveFirst = resolve;
    });
    vi.mocked(accountMock.updateProfile).mockReturnValueOnce(first);

    const call1 = userStore.saveProfile({ displayName: 'A' });
    const call2 = userStore.saveProfile({ displayName: 'B' });

    resolveFirst(makeUser({ displayName: 'A' }));
    await Promise.all([call1, call2]);

    expect(accountMock.updateProfile).toHaveBeenCalledTimes(1);
  });

  it('tells the caller whether anything was saved', async () => {
    const { accountMock, userStore } = await loadModules();
    let resolveFirst!: (value: ReturnType<typeof makeUser>) => void;
    const first = new Promise<ReturnType<typeof makeUser>>((resolve) => {
      resolveFirst = resolve;
    });
    vi.mocked(accountMock.updateProfile).mockReturnValueOnce(first);

    const call1 = userStore.saveProfile({ displayName: 'A' });
    const call2 = userStore.saveProfile({ displayName: 'B' });
    resolveFirst(makeUser({ displayName: 'A' }));

    expect(await call2).toBe(false);
    expect(await call1).toBe(true);
  });
});

describe('chooseAvatar', () => {
  it('returns a data url and uploads nothing on its own', async () => {
    const { accountMock, userStore } = await loadModules();
    const original = makeUser({ avatarUrl: 'https://cdn/old.png' });
    userStore.currentUser.set(original);
    vi.mocked(accountMock.pickAvatar).mockResolvedValue({ data: 'QUJD', mime: 'image/png' });

    const src = await userStore.chooseAvatar();

    expect(src).toBe('data:image/png;base64,QUJD');
    expect(accountMock.uploadAvatar).not.toHaveBeenCalled();
    expect(get(userStore.currentUser)).toEqual(original);
  });

  it.each([
    ['cancelled dialog', { data: '', mime: '' }],
    ['payload without a type', { data: 'QUJD', mime: '' }],
    ['type without a payload', { data: '', mime: 'image/png' }],
  ])('returns nothing for %s', async (_name, image) => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.pickAvatar).mockResolvedValue(image);

    expect(await userStore.chooseAvatar()).toBe('');
    expect(accountMock.uploadAvatar).not.toHaveBeenCalled();
  });

  it('propagates a failure instead of returning an empty selection', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.pickAvatar).mockRejectedValue(new accountMock.AccountError('avatar_too_large'));

    await expect(userStore.chooseAvatar()).rejects.toMatchObject({ code: 'avatar_too_large' });
    expect(get(userStore.pickingAvatar)).toBe(false);
  });
});

describe('saveAvatar', () => {
  it('uploads the cropped payload and updates currentUser.avatarUrl', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.uploadAvatar).mockResolvedValue(makeUser({ avatarUrl: 'https://cdn/avatar.webp' }));

    await userStore.saveAvatar('QUJD', { x: 8, y: 16, size: 240 });

    expect(accountMock.uploadAvatar).toHaveBeenCalledWith('QUJD', { x: 8, y: 16, size: 240 });
    expect(get(userStore.currentUser)?.avatarUrl).toBe('https://cdn/avatar.webp');
  });

  it('refuses an empty payload', async () => {
    const { accountMock, userStore } = await loadModules();

    await expect(userStore.saveAvatar('', { x: 0, y: 0, size: 0 })).rejects.toMatchObject({ code: 'invalid_avatar' });
    expect(accountMock.uploadAvatar).not.toHaveBeenCalled();
  });

  it('keeps the previous user and clears the flag when the upload fails', async () => {
    const { accountMock, userStore } = await loadModules();
    const original = makeUser({ avatarUrl: 'https://cdn/old.png' });
    userStore.currentUser.set(original);
    vi.mocked(accountMock.uploadAvatar).mockRejectedValue(new accountMock.AccountError('unsupported_avatar'));

    await expect(userStore.saveAvatar('QUJD', { x: 0, y: 0, size: 240 })).rejects.toMatchObject({ code: 'unsupported_avatar' });
    expect(get(userStore.currentUser)).toEqual(original);
    expect(get(userStore.uploadingAvatar)).toBe(false);
  });
});

describe('deleteAvatar', () => {
  it('results in avatarUrl being empty', async () => {
    const { accountMock, userStore } = await loadModules();
    userStore.currentUser.set(makeUser({ avatarUrl: 'https://cdn/avatar.png' }));
    vi.mocked(accountMock.removeAvatar).mockResolvedValue(makeUser({ avatarUrl: '' }));

    await userStore.deleteAvatar();

    expect(get(userStore.currentUser)?.avatarUrl).toBe('');
  });
});

describe('offline mode and reconnect', () => {
  class FakeWindow {
    listeners = new Map<string, Array<(event: unknown) => void>>();

    addEventListener(type: string, handler: (event: unknown) => void) {
      const list = this.listeners.get(type) ?? [];
      list.push(handler);
      this.listeners.set(type, list);
    }

    removeEventListener(type: string, handler: (event: unknown) => void) {
      const next = (this.listeners.get(type) ?? []).filter((item) => item !== handler);
      if (next.length) this.listeners.set(type, next);
      else this.listeners.delete(type);
    }

    dispatchEvent(type: string) {
      for (const handler of this.listeners.get(type) ?? []) handler({ type });
      return true;
    }

    listenerCount(type: string) {
      return (this.listeners.get(type) ?? []).length;
    }
  }

  let win: FakeWindow;

  beforeEach(() => {
    win = new FakeWindow();
    vi.stubGlobal('window', win);
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  function offlineState() {
    return { status: 'offline', user: makeUser({ avatarUrl: 'data:image/webp;base64,AAAA' }), reason: 'network_error' };
  }

  it('stops the offline retry loop after a background request loses this session', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession)
      .mockResolvedValueOnce(offlineState() as never)
      .mockResolvedValue({ status: 'unauthenticated' } as never);
    const dispose = await userStore.initAuth();
    expect(win.listenerCount('online')).toBe(1);
    rejection.fire?.();
    await vi.advanceTimersByTimeAsync(60000);
    expect(get(userStore.currentUser)).toBeNull();
    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(win.listenerCount('online')).toBe(0);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);
    dispose();
  });

  it('enters offline mode with the cached profile when the server cannot be reached', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue(offlineState() as never);

    await userStore.initAuth();

    expect(get(userStore.authState)).toBe('offline');
    expect(get(userStore.isOffline)).toBe(true);
    expect(get(userStore.currentUser)?.username).toBe('egor');
    expect(get(userStore.currentUser)?.avatarUrl).toBe('data:image/webp;base64,AAAA');
    expect(get(userStore.authReason)).toBe('network_error');
    expect(win.listenerCount('online')).toBe(1);
  });

  it('stops reconnecting after teardown even when an offline reply arrives late', async () => {
    const { accountMock, userStore } = await loadModules();
    let finish!: (value: ReturnType<typeof offlineState>) => void;
    vi.mocked(accountMock.bootstrapSession)
      .mockResolvedValueOnce(offlineState() as never)
      .mockReturnValueOnce(new Promise((resolve) => {
        finish = resolve as typeof finish;
      }) as never)
      .mockResolvedValue(offlineState() as never);
    const owner = new AbortController();
    const release = await userStore.initAuth(owner.signal);
    expect(win.listenerCount('online')).toBe(1);
    await vi.advanceTimersByTimeAsync(15000);
    owner.abort();
    expect(win.listenerCount('online')).toBe(0);
    finish(offlineState());
    await vi.advanceTimersByTimeAsync(60000);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);
    const close = await userStore.initAuth();
    release();
    expect(win.listenerCount('online')).toBe(1);
    close();
    expect(win.listenerCount('online')).toBe(0);
    expect(vi.getTimerCount()).toBe(0);
  });

  it('retries bootstrap once the first backoff delay elapses while still offline', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue(offlineState() as never);

    await userStore.initAuth();
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(14999);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(1);

    await vi.advanceTimersByTimeAsync(1);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);
  });

  it('stops retrying once a retry restores the authenticated session', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession)
      .mockResolvedValueOnce(offlineState() as never)
      .mockResolvedValue({ status: 'authenticated', user: makeUser(), reason: '' } as never);

    await userStore.initAuth();
    await vi.advanceTimersByTimeAsync(15000);

    expect(get(userStore.authState)).toBe('authenticated');
    expect(get(userStore.authReason)).toBe('');
    expect(win.listenerCount('online')).toBe(0);

    const settled = vi.mocked(accountMock.bootstrapSession).mock.calls.length;
    await vi.advanceTimersByTimeAsync(120000);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(settled);
  });

  it('stops retrying and clears the cached user once the server rejects the credential', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession)
      .mockResolvedValueOnce(offlineState() as never)
      .mockResolvedValue({ status: 'unauthenticated', user: emptyUser(), reason: '' } as never);

    await userStore.initAuth();
    await vi.advanceTimersByTimeAsync(15000);

    expect(get(userStore.authState)).toBe('unauthenticated');
    expect(get(userStore.currentUser)).toBeNull();
    expect(win.listenerCount('online')).toBe(0);

    const settled = vi.mocked(accountMock.bootstrapSession).mock.calls.length;
    await vi.advanceTimersByTimeAsync(120000);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(settled);
  });

  it('retries immediately when the system reports the network is back', async () => {
    const { accountMock, userStore } = await loadModules();
    vi.mocked(accountMock.bootstrapSession).mockResolvedValue(offlineState() as never);

    await userStore.initAuth();
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(1);

    win.dispatchEvent('online');
    await vi.advanceTimersByTimeAsync(0);

    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);
  });

  it('keeps a single pending retry when the network event races the backoff timer', async () => {
    const { accountMock, userStore } = await loadModules();
    let release!: (value: unknown) => void;
    vi.mocked(accountMock.bootstrapSession)
      .mockResolvedValueOnce(offlineState() as never)
      .mockReturnValueOnce(
        new Promise((r) => {
          release = r as (value: unknown) => void;
        }) as never,
      )
      .mockResolvedValue(offlineState() as never);

    await userStore.initAuth();
    await vi.advanceTimersByTimeAsync(15000);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(2);

    win.dispatchEvent('online');
    release(offlineState());
    await vi.advanceTimersByTimeAsync(0);

    const settled = vi.mocked(accountMock.bootstrapSession).mock.calls.length;
    await vi.advanceTimersByTimeAsync(29999);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(settled);
    await vi.advanceTimersByTimeAsync(1);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(settled + 1);
    await vi.advanceTimersByTimeAsync(30000);
    expect(accountMock.bootstrapSession).toHaveBeenCalledTimes(settled + 1);
  });
});


describe('profile customization session ownership', () => {
  it('keeps a new profile save busy until its own reply arrives', async () => {
    const { accountMock, userStore } = await loadModules();
    userStore.currentUser.set(makeUser());
    type User = ReturnType<typeof makeUser>;
    let old!: (user: User) => void;
    let fresh!: (user: User) => void;
    vi.mocked(accountMock.updateProfile)
      .mockReturnValueOnce(new Promise((resolve) => { old = resolve; }))
      .mockReturnValueOnce(new Promise((resolve) => { fresh = resolve; }));
    const previous = userStore.saveProfile({ bio: 'old reply' });
    const next = makeUser({ id: 'u2', username: 'next' });
    userStore.currentUser.set(next);
    const current = userStore.saveProfile({ bio: 'new reply' });
    old(makeUser());
    await expect(previous).rejects.toMatchObject({ code: 'unauthenticated' });
    expect(get(userStore.savingProfile)).toBe(true);
    fresh({ ...next, bio: 'new reply' });
    expect(await current).toBe(true);
    expect(get(userStore.savingProfile)).toBe(false);
    expect(get(userStore.currentUser)?.bio).toBe('new reply');
  });

  it('ignores a saved profile from an earlier login of the same account', async () => {
    const { accountMock, userStore } = await loadModules();
    const user = makeUser();
    userStore.currentUser.set(user);
    userStore.authState.set('authenticated');
    let finish!: (user: ReturnType<typeof makeUser>) => void;
    vi.mocked(accountMock.updateProfile).mockReset().mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const pending = userStore.saveProfile({ bio: 'old reply' });
    vi.mocked(accountMock.logout).mockResolvedValueOnce(undefined);
    await userStore.signOut();
    vi.mocked(accountMock.login).mockResolvedValue(user);
    await userStore.signIn({ emailOrUsername: user.username, password: 'password' });
    finish({ ...user, bio: 'old reply' });
    await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
    expect(get(userStore.currentUser)).toEqual(user);
    expect(get(userStore.authState)).toBe('authenticated');
  });

  it('does not restore the previous account when saving finishes after an account switch', async () => {
    const { accountMock, userStore } = await loadModules();
    const first = makeUser();
    const second = makeUser({ id: 'u2', username: 'other' });
    userStore.currentUser.set(first);
    let resolve!: (value: typeof first) => void;
    vi.mocked(accountMock.updateProfile).mockReturnValue(new Promise((done) => { resolve = done; }));
    const pending = userStore.saveProfile({ bio: 'Updated' });
    userStore.currentUser.set(second);
    resolve({ ...first, bio: 'Updated' });
    await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
    expect(get(userStore.currentUser)).toEqual(second);
    expect(get(userStore.savingProfile)).toBe(false);
  });
});

describe('avatar session ownership', () => {
  type Change = 'a sign-out' | 'another account signing in';
  const CHANGES: Change[] = ['a sign-out', 'another account signing in'];
  const second = makeUser({ id: 'u2', username: 'other' });
  type Modules = Awaited<ReturnType<typeof loadModules>>;

  async function inFlight(which: 'upload' | 'removal') {
    const mods = await loadModules();
    const { accountMock, userStore } = mods;
    userStore.currentUser.set(makeUser({ avatarUrl: 'https://cdn/old.png' }));
    userStore.authState.set('authenticated');
    let answer!: { resolve: (user: ReturnType<typeof makeUser>) => void; reject: (err: unknown) => void };
    const call = new Promise<ReturnType<typeof makeUser>>((resolve, reject) => (answer = { resolve, reject }));
    if (which === 'upload') vi.mocked(accountMock.uploadAvatar).mockReturnValue(call as never);
    else vi.mocked(accountMock.removeAvatar).mockReturnValue(call as never);
    const pending = which === 'upload' ? userStore.saveAvatar('QUJD', { x: 0, y: 0, size: 240 }) : userStore.deleteAvatar();
    return { ...mods, answer, pending };
  }

  function change(userStore: Modules['userStore'], how: Change) {
    if (how === 'a sign-out') {
      userStore.currentUser.set(null);
      userStore.authState.set('unauthenticated');
    } else {
      userStore.currentUser.set(second);
      userStore.authState.set('authenticated');
    }
  }

  for (const which of ['upload', 'removal'] as const) {
    const flag = which === 'upload' ? 'uploadingAvatar' : 'removingAvatar';
    const call = which === 'upload' ? 'an upload' : 'a removal';

    for (const how of CHANGES) {
      it(`${call} answered after ${how} leaves the new session's user untouched`, async () => {
        const { userStore, answer, pending } = await inFlight(which);
        change(userStore, how);
        const before = get(userStore.currentUser);

        answer.resolve(makeUser({ avatarUrl: which === 'upload' ? 'https://cdn/new.webp' : '' }));

        await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
        expect(get(userStore.currentUser)).toEqual(before);
        expect(get(userStore[flag])).toBe(false);
      });
    }

    it(`ignores a late ${which} refusal after signing in again to the same user`, async () => {
      const { accountMock, userStore, answer, pending } = await inFlight(which);
      change(userStore, 'a sign-out');
      const replacement = makeUser();
      userStore.currentUser.set(replacement);
      userStore.authState.set('authenticated');
      answer.reject(new accountMock.AccountError('unauthenticated'));
      await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
      expect(get(userStore.authState)).toBe('authenticated');
      expect(get(userStore.currentUser)).toEqual(replacement);
    });

    it(`the old session's failed ${which} does not sign the new account out`, async () => {
      const { accountMock, userStore, answer, pending } = await inFlight(which);
      change(userStore, 'another account signing in');

      answer.reject(new accountMock.AccountError('unauthenticated'));

      await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
      expect(get(userStore.currentUser)).toEqual(second);
      expect(get(userStore.authState)).toBe('authenticated');
      expect(get(userStore[flag])).toBe(false);
    });

    it(`a failed ${which} that found the same account's session gone still signs it out`, async () => {
      const { accountMock, userStore, answer, pending } = await inFlight(which);

      answer.reject(new accountMock.AccountError('unauthenticated'));

      await expect(pending).rejects.toMatchObject({ code: 'unauthenticated' });
      expect(get(userStore.currentUser)).toBeNull();
      expect(get(userStore.authState)).toBe('unauthenticated');
    });
  }
});
