import { get } from 'svelte/store';
import { afterEach, describe, expect, it } from 'vitest';
import { askForBios, biosPrompt, type BiosCheck } from './biosPrompt';

afterEach(() => {
  get(biosPrompt)?.settle(false);
  biosPrompt.set(null);
});

async function checking(platform = 'ps2'): Promise<BiosCheck> {
  const answer = askForBios(platform, false);
  get(biosPrompt)!.settle(true);
  const check = await answer;
  expect(check).not.toBeNull();
  expect(get(biosPrompt)?.checking).toBe(true);
  return check!;
}

describe('the BIOS prompt while a check runs', () => {
  it('closes when the player closes it, and the check it already answered is not answered again', async () => {
    const answers: (BiosCheck | null)[] = [];
    const answer = askForBios('ps2', false);
    void answer.then((value) => answers.push(value));
    get(biosPrompt)!.settle(true);
    const check = await answer;

    get(biosPrompt)!.settle(false);
    get(biosPrompt)?.settle(true);
    await Promise.resolve();

    expect(get(biosPrompt)).toBeNull();
    expect(answers).toEqual([check]);
    check!.done();
    expect(get(biosPrompt)).toBeNull();
  });

  it('asks a "still missing" from the closed check again in a new prompt', async () => {
    const check = await checking();
    const first = get(biosPrompt)!.id;
    get(biosPrompt)!.settle(false);

    const again = askForBios('ps2', true, check);

    const shown = get(biosPrompt)!;
    expect(shown.id).not.toBe(first);
    expect(shown.stillMissing).toBe(true);
    expect(shown.checking).toBe(false);
    shown.settle(false);
    await expect(again).resolves.toBeNull();
  });

  it('does not close a newer launch’s prompt, by its stale view or its check', async () => {
    const check = await checking();
    const stale = get(biosPrompt)!;
    stale.settle(false);
    const newer = askForBios('ps1', false);
    const shown = get(biosPrompt)!;

    stale.settle(false);
    check.done();

    expect(get(biosPrompt)).toBe(shown);
    shown.settle(false);
    await expect(newer).resolves.toBeNull();
  });
});
