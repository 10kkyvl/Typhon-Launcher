import type { Update as WireUpdate, VerifyState as WireVerify } from '../../../bindings/typhon/internal/updates';
import type { Update, VerifyState } from './updates';

export function toUpdate(item: WireUpdate): Update {
  const { availability, plan } = item;
  return {
    ...item,
    state: item.state || 'idle',
    step: item.step || undefined,
    availability: { ...availability, kind: availability.kind || 'none' },
    plan: plan && {
      ...plan,
      steps: (plan.steps ?? []).flatMap((step) => (step.kind ? [{ ...step, kind: step.kind }] : [])),
    },
  };
}

export function toVerifyState(state: WireVerify): VerifyState {
  return { ...state, method: state.method || 'pending' };
}
