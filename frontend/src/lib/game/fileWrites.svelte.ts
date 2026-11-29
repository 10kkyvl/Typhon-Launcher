import type { MessageKey } from '../i18n';

/** A write that changes what a game starts or its files: of the properties dialog, or the installed row's file. */
export type FileWrite = { kind: 'compat' } | { kind: 'exe'; how: 'pick' | 'browse' } | { kind: 'saves'; how: 'browse' | 'reset' };

/** A write that runs, and what began it (`by`: a dialog's mount, a list), which alone says its outcome. */
export type RunningWrite = FileWrite & { by: object };

/** What a control held by a running write says it waits for. */
export const fileWriteHeld = {
  compat: 'modals.propertiesHeldCompat',
  exe: 'modals.propertiesHeldExe',
  saves: 'modals.propertiesHeldSaves',
} as const satisfies Record<FileWrite['kind'], MessageKey>;

/**
 * The file writes of a game, one at a time. Go's Enable takes the executable's folder at its start
 * and places the wrapper files there, and Go does not guard SetExecutable: an executable set while a
 * switch runs leaves the files beside the old one, so the properties dialog and the installed row's
 * "Choose launch file" both take the game's slot. The saves folder, which Enable never reads, takes
 * it too because the dialog shows one write at a time. Kept by game, not by opening: a write goes on
 * when its dialog closes (a file dialog has no owner window), so a dialog of that game opened again
 * holds the others until it ends; a dialog of another game is free. `fileWrites` is module state,
 * like a store: what runs is a fact about the game, and a dialog torn down (a language switch, Big
 * Picture, a new session) leaves its writes running for every dialog mounted after it. A write that
 * never answers holds its game for the session.
 */
export function createFileWrites() {
  let running = $state.raw<Record<string, RunningWrite>>({});

  return {
    /** The write that runs for the game, if any. */
    of: (gameId: string | undefined): RunningWrite | null => (gameId !== undefined && gameId in running ? running[gameId] : null),

    /** Takes the game for `write` begun by `by`; returns how to give it back, or null when another write holds it. */
    start(gameId: string, write: FileWrite, by: object): (() => void) | null {
      if (gameId in running) return null;
      const mine = { ...write, by };
      running = { ...running, [gameId]: mine };
      return () => {
        if (running[gameId] !== mine) return;
        running = Object.fromEntries(Object.entries(running).filter(([id]) => id !== gameId));
      };
    },
  };
}

export const fileWrites = createFileWrites();
