/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/

// Balance ledger entry types are a fixed business vocabulary (see the
// LedgerEntry* constants in model/business.go). The console, the export filter
// and the customer financial-details page must name them identically, so the
// list lives in one place instead of being re-declared per screen.
export const LEDGER_ENTRY_TYPES = [
  { value: 'topup', labelKey: 'Top-up' },
  { value: 'manual_credit', labelKey: 'Manual credit' },
  { value: 'manual_debit', labelKey: 'Manual debit' },
  { value: 'compensation', labelKey: 'Compensation' },
  { value: 'freeze', labelKey: 'Freeze' },
  { value: 'unfreeze', labelKey: 'Unfreeze' },
  { value: 'opening_balance', labelKey: 'Opening balance' },
  { value: 'consumption', labelKey: 'Consumption' },
  { value: 'consumption_refund', labelKey: 'Consumption refund' },
] as const

export type LedgerEntryType = (typeof LEDGER_ENTRY_TYPES)[number]['value']

const LEDGER_ENTRY_LABEL_KEYS = new Map<string, string>(
  LEDGER_ENTRY_TYPES.map((entry) => [entry.value, entry.labelKey])
)

/**
 * Resolves an entry type to its translation key. An unknown type is returned
 * as-is so a newly introduced backend entry type still renders something
 * meaningful instead of an empty cell.
 */
export function ledgerEntryLabelKey(entryType: string): string {
  return LEDGER_ENTRY_LABEL_KEYS.get(entryType) ?? entryType
}
