import { describe, expect, it } from 'vitest';

// libraryErrorText says Go's words for a code alone, and for a library or emulator code those words
// are a clause that does not say what failed. A failure is said with its action (actionErrorText) or,
// when it can land after its surface is gone, with an action that names its target (lateErrorText).
// The places below say the code's words alone on purpose.
const sources = import.meta.glob<string>(['../../**/*.svelte', '../../**/*.ts', '!../../**/*.test.ts', '!../../**/node_modules/**'], {
  query: '?raw',
  import: 'default',
  eager: true,
});
const ALONE: Record<string, string> = {
  './errors.ts': 'defines it',
  '../services/library.ts': 'the installer notice and the cloud wait: a code matched first, whose words are a whole sentence',
  '../components/CollectionModal.svelte': "a refused name: the name field's error, under its label",
  '../../routes/installed/InstalledAddGame.svelte': "a refusal in the dialog: the executable field's error, under its label",
  '../../routes/installed/InstalledList.svelte': 'the reason of a broken game, said after its row\'s "The game does not start:"',
  '../../routes/installed/Installed.svelte': 'the games list that did not arrive: GetGames answers no code, the notice says its own sentence',
  '../../routes/library/Library.svelte': 'the games list that did not arrive: GetGames answers no code, the notice says its own sentence',
  '../components/profile/GamePicker.svelte': 'the games list that did not arrive: GetGames answers no code, the notice says its own sentence',
};

describe("a library or emulator code's words alone", () => {
  it('are said only where the place names what failed, or the code is a sentence', () => {
    const users = Object.entries(sources)
      .filter(([, source]) => /\blibraryErrorText\b/.test(source))
      .map(([path]) => path)
      .sort();
    expect(users).toEqual(Object.keys(ALONE).sort());
  });
});
