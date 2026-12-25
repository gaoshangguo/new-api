import { describe, expect, test } from 'vitest'

import { LEDGER_ENTRY_TYPES, ledgerEntryLabelKey } from '../ledger-entry-types'

describe('ledger entry type vocabulary', () => {
  test('maps every known backend entry type to a translation key', () => {
    // These literals come from the LedgerEntry* constants in
    // model/business.go. A type that is missing here renders as a raw code.
    const backendTypes = [
      'topup',
      'manual_credit',
      'manual_debit',
      'compensation',
      'freeze',
      'unfreeze',
      'opening_balance',
      'consumption',
      'consumption_refund',
    ]
    for (const entryType of backendTypes) {
      expect(ledgerEntryLabelKey(entryType)).not.toBe(entryType)
    }
    expect(LEDGER_ENTRY_TYPES.map((entry) => entry.value)).toEqual(backendTypes)
  })

  test('falls back to the raw value for an unknown entry type', () => {
    expect(ledgerEntryLabelKey('future_type')).toBe('future_type')
  })
})
