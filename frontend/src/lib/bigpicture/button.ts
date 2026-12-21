// Gamepad confirmation calls click() on the focused control. Native disabled
// would drop that focus. Keep pending commands in place and allow navigation
// to held controls so the player can read the reason before trying again.
export function bpAction(pending: boolean, run: () => unknown, reason = '') {
  return {
    'aria-busy': pending || undefined,
    'aria-disabled': reason ? true : undefined,
    'data-bp-held': reason ? 'true' : undefined,
    onclick: pending || reason ? refuse : run,
  };
}

function refuse(event: MouseEvent) {
  event.preventDefault();
  event.stopPropagation();
}
