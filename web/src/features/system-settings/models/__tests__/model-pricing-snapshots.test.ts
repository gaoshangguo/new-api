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
import { describe, expect, test } from 'vitest'

import type { PriceDisplay } from '../model-pricing-core'
import {
  buildModelSnapshots,
  getModeLabel,
  getPriceDetail,
  getPriceSummary,
  getSnapshotSignature,
  isBasePricingUnset,
  type ModelPricingSnapshotInput,
} from '../model-pricing-snapshots'
import { usdToDisplayValue } from '../pricing-currency'

const identity = (key: string) => key

const cnyDisplay: PriceDisplay = {
  symbol: '¥',
  rate: 7.3,
  toDisplay: (usdValue) => usdToDisplayValue(usdValue, 7.3),
}

function snapshotInput(overrides: Partial<ModelPricingSnapshotInput> = {}) {
  const empty: Record<string, string> = {}
  return {
    modelPrice: JSON.stringify(empty),
    modelRatio: JSON.stringify(empty),
    cacheRatio: JSON.stringify(empty),
    createCacheRatio: JSON.stringify(empty),
    completionRatio: JSON.stringify(empty),
    imageRatio: JSON.stringify(empty),
    audioRatio: JSON.stringify(empty),
    audioCompletionRatio: JSON.stringify(empty),
    billingMode: JSON.stringify(empty),
    billingExpr: JSON.stringify(empty),
    billingDurationPrice: JSON.stringify(empty),
    billingTokenPrice: JSON.stringify(empty),
    billingDurationPriceRef: JSON.stringify(empty),
    billingTokenPriceRef: JSON.stringify(empty),
    ...overrides,
  }
}

const perDurationInput = (prices: Record<string, number>) =>
  snapshotInput({
    billingMode: JSON.stringify({ 'seedance-video': 'per_duration' }),
    billingDurationPrice: JSON.stringify({ 'seedance-video': prices }),
  })

const videoTokenInput = (prices: Record<string, number>) =>
  snapshotInput({
    billingMode: JSON.stringify({ 'seedance-video': 'video_token' }),
    billingTokenPrice: JSON.stringify({ 'seedance-video': prices }),
  })

describe('model pricing snapshots - reference video prices', () => {
  test('per-duration snapshots expose reference video prices separately', () => {
    const [row] = buildModelSnapshots(
      snapshotInput({
        billingMode: JSON.stringify({ 'seedance-video': 'per_duration' }),
        billingDurationPrice: JSON.stringify({
          'seedance-video': { default: 0.04, '720p': 0.02 },
        }),
        billingDurationPriceRef: JSON.stringify({
          'seedance-video': { default: 0.03, '1080p': 0.045 },
        }),
      })
    )

    expect(row.durationPrices).toEqual({ '720p': '0.02', default: '0.04' })
    expect(row.durationPricesRefVideo).toEqual({
      '1080p': '0.045',
      default: '0.03',
    })
  })

  test('a model priced only for reference video requests is still listed', () => {
    const [row] = buildModelSnapshots(
      snapshotInput({
        billingMode: JSON.stringify({ 'seedance-video': 'video_token' }),
        billingTokenPriceRef: JSON.stringify({
          'seedance-video': { '1080p': 1.4 },
        }),
      })
    )

    expect(row.billingMode).toBe('video-token')
    expect(row.tokenPricesRefVideo).toEqual({ '1080p': '1.4' })
  })

  test('signature captures reference video price changes', () => {
    const build = (refPrice: number) =>
      buildModelSnapshots(
        snapshotInput({
          billingMode: JSON.stringify({ 'seedance-video': 'video_token' }),
          billingTokenPrice: JSON.stringify({
            'seedance-video': { '1080p': 1.8 },
          }),
          billingTokenPriceRef: JSON.stringify({
            'seedance-video': { '1080p': refPrice },
          }),
        })
      )[0]

    expect(getSnapshotSignature(build(1.4))).not.toBe(
      getSnapshotSignature(build(1.45))
    )
  })
})

describe('model pricing snapshots - per-duration billing', () => {
  test('buildModelSnapshots infers per-duration mode and per-resolution prices', () => {
    const rows = buildModelSnapshots(
      perDurationInput({ '720p': 0.027, '1080p': 0.041, '4k': 0.081 })
    )

    expect(rows).toHaveLength(1)
    expect(rows[0].name).toBe('seedance-video')
    expect(rows[0].billingMode).toBe('per-duration')
    expect(rows[0].durationPrices).toEqual({
      '720p': '0.027',
      '1080p': '0.041',
      '4k': '0.081',
    })
    expect(rows[0].hasConflict).toBe(false)
  })

  test('getModeLabel maps per-duration to its display label', () => {
    expect(getModeLabel('per-duration')).toBe('Per-duration')
  })

  test('per-duration price summary lists each configured resolution', () => {
    const [row] = buildModelSnapshots(
      perDurationInput({ '720p': 0.027, '1080p': 0.041, '4k': 0.081 })
    )

    expect(getPriceSummary(row, identity)).toBe(
      '720p $0.027 · 1080p $0.041 · 4k $0.081'
    )
    expect(getPriceDetail(row, identity)).toBe('Charged by generated duration')
  })

  test('isBasePricingUnset treats per-duration as configured', () => {
    const [row] = buildModelSnapshots(perDurationInput({ '720p': 0.027 }))
    expect(isBasePricingUnset(row)).toBe(false)
  })

  test('snapshot signature captures resolution price changes', () => {
    const [before] = buildModelSnapshots(perDurationInput({ '720p': 0.027 }))
    const [after] = buildModelSnapshots(perDurationInput({ '720p': 0.031 }))

    expect(getSnapshotSignature(before)).not.toBe(getSnapshotSignature(after))
  })
})

describe('model pricing snapshots - video token billing', () => {
  test('buildModelSnapshots infers video-token mode and per-resolution token prices', () => {
    const rows = buildModelSnapshots(
      videoTokenInput({ '720p': 1.2, '1080p': 1.8 })
    )

    expect(rows).toHaveLength(1)
    expect(rows[0].billingMode).toBe('video-token')
    expect(rows[0].tokenPrices).toEqual({ '720p': '1.2', '1080p': '1.8' })
    expect(rows[0].hasConflict).toBe(false)
  })

  test('getModeLabel maps video-token to its display label', () => {
    expect(getModeLabel('video-token')).toBe('Video Token')
  })

  test('video-token price summary lists each configured resolution per 1M tokens', () => {
    const [row] = buildModelSnapshots(
      videoTokenInput({ '720p': 1.2, '1080p': 1.8 })
    )

    expect(getPriceSummary(row, identity)).toBe(
      '720p $1.2/1M tokens · 1080p $1.8/1M tokens'
    )
    expect(getPriceDetail(row, identity)).toBe('Charged by video tokens')
  })

  test('isBasePricingUnset treats video-token as configured', () => {
    const [row] = buildModelSnapshots(videoTokenInput({ '1080p': 1.8 }))
    expect(isBasePricingUnset(row)).toBe(false)
  })

  test('snapshot signature captures token price changes', () => {
    const [before] = buildModelSnapshots(videoTokenInput({ '1080p': 1.8 }))
    const [after] = buildModelSnapshots(videoTokenInput({ '1080p': 2.4 }))

    expect(getSnapshotSignature(before)).not.toBe(getSnapshotSignature(after))
  })
})

describe('model pricing snapshots - currency display', () => {
  test('per-token summary converts the USD input price into the display currency', () => {
    const [row] = buildModelSnapshots(
      snapshotInput({
        modelRatio: JSON.stringify({ 'gpt-4o': '1.25' }),
      })
    )

    expect(getPriceSummary(row, identity, cnyDisplay)).toBe('Input ¥18.25')
    expect(getPriceDetail(row, identity, cnyDisplay)).toBe(
      'Base input price only'
    )
  })

  test('per-duration summary renders each resolution in the display currency', () => {
    const [row] = buildModelSnapshots(
      perDurationInput({ '720p': 0.027, '1080p': 0.041 })
    )

    expect(getPriceSummary(row, identity, cnyDisplay)).toBe(
      '720p ¥0.1971 · 1080p ¥0.2993'
    )
  })
})
