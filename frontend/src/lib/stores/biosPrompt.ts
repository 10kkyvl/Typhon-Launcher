import { writable } from 'svelte/store';

// BiosPrompt asks the player to put a BIOS dump in place. settle(true) means
// "check again", settle(false) gives the launch up; while a check runs it only
// closes the prompt.
export interface BiosPrompt {
  /** The same for one question and every check made from it; a new launch's question has another. */
  id: number;
  platform: string;
  stillMissing: boolean;
  /** "Check again" was pressed: the launch is tried again and the prompt stays, busy, until it answers or is closed. */
  checking: boolean;
  settle: (retry: boolean) => void;
}

/**
 * The player pressed "Check again": the prompt stays on screen while the launch is tried again.
 * `done` closes it; asking again with this check (`askForBios(…, check)`) answers in the same prompt,
 * or in a new one when the player closed it meanwhile.
 */
export interface BiosCheck {
  done: () => void;
}

export const biosPrompt = writable<BiosPrompt | null>(null);

interface Question {
  id: number;
  // The answer the open view waits for; a view whose check runs has given its answer already.
  settle: (retry: boolean) => void;
}

const checks = new WeakMap<BiosCheck, Question>();
let open: Question | null = null;
let asked = 0;

export function askForBios(platform: string, stillMissing: boolean, check?: BiosCheck): Promise<BiosCheck | null> {
  const again = check ? checks.get(check) : undefined;
  if (!again || again !== open) open?.settle(false);
  return new Promise((resolve) => {
    const question: Question = again && again === open ? again : { id: (asked += 1), settle: () => {} };
    const close = () => {
      if (open !== question) return;
      open = null;
      biosPrompt.set(null);
    };
    let answered = false;
    const view: BiosPrompt = {
      id: question.id,
      platform,
      stillMissing,
      checking: false,
      settle(retry) {
        if (answered || open !== question) return;
        answered = true;
        question.settle = () => {};
        if (!retry) {
          close();
          resolve(null);
          return;
        }
        // The launch goes on past the BIOS check and has no cancel: closing only lets the player go.
        // A later "still missing" finds this question closed and is asked in a new prompt.
        biosPrompt.set({
          ...view,
          checking: true,
          settle(again) {
            if (!again) close();
          },
        });
        const next: BiosCheck = { done: close };
        checks.set(next, question);
        resolve(next);
      },
    };
    question.settle = view.settle;
    open = question;
    biosPrompt.set(view);
  });
}
