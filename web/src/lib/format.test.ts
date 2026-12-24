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
import { beforeEach, describe, expect, it } from 'vitest'

import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import {
  parseQuotaFromDollars,
  quotaUnitsToDollars,
  quotaUnitsToEditableAmount,
} from './format'

function setCurrency(
  quotaDisplayType: 'USD' | 'CNY',
  usdExchangeRate: number
) {
  useSystemConfigStore.setState({
    config: {
      ...useSystemConfigStore.getState().config,
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType,
        usdExchangeRate,
      },
    },
  })
}

describe('quota round-trip for currency inputs', () => {
  beforeEach(() => setCurrency('CNY', 7.3))

  // Quota is an integer count of 1/QuotaPerUnit currency units, so an amount
  // entered in CNY cannot be represented exactly. The raw reverse conversion is
  // therefore float noise ("1000.0000045999999"), which an operator cannot read
  // and which re-saving silently rounds. Form inputs must use the rounded form.
  it('rounds the reverse conversion instead of exposing float noise', () => {
    const quota = parseQuotaFromDollars(1000)

    expect(quota).toBe(68493151)
    expect(quotaUnitsToDollars(quota)).not.toBe(1000)
    expect(quotaUnitsToEditableAmount(quota)).toBe(1000)
  })

  it('keeps an edited budget stable across repeated open/save cycles', () => {
    for (const amount of [0.01, 1, 10, 730, 2999, 12345.67]) {
      const quota = parseQuotaFromDollars(amount)
      const shown = quotaUnitsToEditableAmount(quota)

      expect(shown).toBe(amount)
      expect(parseQuotaFromDollars(shown)).toBe(quota)
    }
  })

  it('shows the USD amount unchanged when USD is the display currency', () => {
    setCurrency('USD', 7.3)

    const quota = parseQuotaFromDollars(100)

    expect(quota).toBe(50000000)
    expect(quotaUnitsToEditableAmount(quota)).toBe(100)
  })
})
