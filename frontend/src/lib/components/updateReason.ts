import type { MessageKey } from '../i18n/catalog/ru';

const keys: Record<string, MessageKey> = {
  new_distribution_revision: 'ui.newDistributionRevisionReason',
  versions_not_comparable: 'ui.versionsNotComparable',
  release_much_smaller: 'ui.updateReleaseMuchSmaller',
  different_edition: 'ui.updateDifferentEdition',
  edition_unverified: 'ui.updateEditionUnverified',
  edition_unknown: 'ui.updateEditionUnknown',
  different_language: 'ui.updateDifferentLanguage',
};

export function updateReasonKey(reason: string): MessageKey {
  return Object.prototype.hasOwnProperty.call(keys, reason) ? keys[reason] : 'ui.updateCompatibilityReview';
}
