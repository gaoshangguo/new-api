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
import * as z from 'zod'

import { combineBillingExpr } from '@/features/pricing/lib/billing-expr'
import { scaleExprPrices } from '@/features/pricing/lib/tier-expr'

import { formatPricingNumber } from './pricing-format'

export const createModelPricingSchema = (t: (key: string) => string) =>
  z.object({
    name: z.string().min(1, t('Model name is required')),
    price: z.string().optional(),
    ratio: z.string().optional(),
    cacheRatio: z.string().optional(),
    createCacheRatio: z.string().optional(),
    completionRatio: z.string().optional(),
    imageRatio: z.string().optional(),
    audioRatio: z.string().optional(),
    audioCompletionRatio: z.string().optional(),
    durationPrice720p: z.string().optional(),
    durationPrice1080p: z.string().optional(),
    durationPrice4k: z.string().optional(),
    durationPriceDefault: z.string().optional(),
    tokenPrice720p: z.string().optional(),
    tokenPrice1080p: z.string().optional(),
    tokenPrice4k: z.string().optional(),
    tokenPriceDefault: z.string().optional(),
    durationPriceRef720p: z.string().optional(),
    durationPriceRef1080p: z.string().optional(),
    durationPriceRef4k: z.string().optional(),
    durationPriceRefDefault: z.string().optional(),
    tokenPriceRef720p: z.string().optional(),
    tokenPriceRef1080p: z.string().optional(),
    tokenPriceRef4k: z.string().optional(),
    tokenPriceRefDefault: z.string().optional(),
  })

export type ModelPricingFormValues = z.infer<
  ReturnType<typeof createModelPricingSchema>
>

export type PricingMode =
  | 'per-token'
  | 'per-request'
  | 'tiered_expr'
  | 'per-duration'
  | 'video-token'

export type LaneKey =
  | 'completion'
  | 'cache'
  | 'createCache'
  | 'image'
  | 'audioInput'
  | 'audioOutput'

export type DurationResolutionKey = '720p' | '1080p' | '4k' | 'default'

export const DURATION_RESOLUTION_KEYS: DurationResolutionKey[] = [
  '720p',
  '1080p',
  '4k',
  'default',
]

export const DURATION_PRICE_FIELD_BY_KEY: Record<
  DurationResolutionKey,
  keyof ModelPricingFormValues
> = {
  '720p': 'durationPrice720p',
  '1080p': 'durationPrice1080p',
  '4k': 'durationPrice4k',
  default: 'durationPriceDefault',
}

export const durationResolutionTitleKeys: Record<
  DurationResolutionKey,
  string
> = {
  '720p': '720p price',
  '1080p': '1080p price',
  '4k': '4k price',
  default: 'Fallback price',
}

export const TOKEN_PRICE_FIELD_BY_KEY: Record<
  DurationResolutionKey,
  keyof ModelPricingFormValues
> = {
  '720p': 'tokenPrice720p',
  '1080p': 'tokenPrice1080p',
  '4k': 'tokenPrice4k',
  default: 'tokenPriceDefault',
}

export const tokenResolutionTitleKeys: Record<DurationResolutionKey, string> = {
  '720p': '720p token price',
  '1080p': '1080p token price',
  '4k': '4k token price',
  default: 'Fallback token price',
}

export const DURATION_PRICE_REF_FIELD_BY_KEY: Record<
  DurationResolutionKey,
  keyof ModelPricingFormValues
> = {
  '720p': 'durationPriceRef720p',
  '1080p': 'durationPriceRef1080p',
  '4k': 'durationPriceRef4k',
  default: 'durationPriceRefDefault',
}

export const TOKEN_PRICE_REF_FIELD_BY_KEY: Record<
  DurationResolutionKey,
  keyof ModelPricingFormValues
> = {
  '720p': 'tokenPriceRef720p',
  '1080p': 'tokenPriceRef1080p',
  '4k': 'tokenPriceRef4k',
  default: 'tokenPriceRefDefault',
}

/**
 * Switch between the two price variants of per-duration / video-token billing.
 * `base` prices apply to requests without a reference video input, `ref` prices
 * apply when the request carries one.
 */
export type PriceVariant = 'base' | 'ref'

export const PRICE_VARIANT_FIELD_MAPS: Record<
  'per-duration' | 'video-token',
  Record<
    PriceVariant,
    Record<DurationResolutionKey, keyof ModelPricingFormValues>
  >
> = {
  'per-duration': {
    base: DURATION_PRICE_FIELD_BY_KEY,
    ref: DURATION_PRICE_REF_FIELD_BY_KEY,
  },
  'video-token': {
    base: TOKEN_PRICE_FIELD_BY_KEY,
    ref: TOKEN_PRICE_REF_FIELD_BY_KEY,
  },
}

export type ModelRatioData = {
  name: string
  price?: string
  ratio?: string
  cacheRatio?: string
  createCacheRatio?: string
  completionRatio?: string
  imageRatio?: string
  audioRatio?: string
  audioCompletionRatio?: string
  durationPrices?: Partial<Record<DurationResolutionKey, string>>
  tokenPrices?: Partial<Record<DurationResolutionKey, string>>
  /** Per-second prices applied when the request carries a reference video. */
  durationPricesRefVideo?: Partial<Record<DurationResolutionKey, string>>
  /** Per-1M-token prices applied when the request carries a reference video. */
  tokenPricesRefVideo?: Partial<Record<DurationResolutionKey, string>>
  billingMode?: PricingMode
  billingExpr?: string
  requestRuleExpr?: string
}

export type PreviewRow = {
  key: string
  label: string
  value: string
  multiline?: boolean
}

export type PriceDisplay = {
  symbol: string
  rate: number
  toDisplay: (usdValue: string) => string
}

export const numericDraftRegex = /^(\d+(\.\d*)?|\.\d*)?$/

export const EMPTY_LANE_PRICES: Record<LaneKey, string> = {
  completion: '',
  cache: '',
  createCache: '',
  image: '',
  audioInput: '',
  audioOutput: '',
}

export const EMPTY_LANE_ENABLED: Record<LaneKey, boolean> = {
  completion: false,
  cache: false,
  createCache: false,
  image: false,
  audioInput: false,
  audioOutput: false,
}

export const ratioFieldByLane: Record<LaneKey, keyof ModelPricingFormValues> = {
  completion: 'completionRatio',
  cache: 'cacheRatio',
  createCache: 'createCacheRatio',
  image: 'imageRatio',
  audioInput: 'audioRatio',
  audioOutput: 'audioCompletionRatio',
}

export const laneConfigs: Array<{
  key: LaneKey
  titleKey: string
  descriptionKey: string
  placeholder: string
}> = [
  {
    key: 'completion',
    titleKey: 'Completion price',
    descriptionKey: 'Output token price for generated tokens.',
    placeholder: '15',
  },
  {
    key: 'cache',
    titleKey: 'Cache read price',
    descriptionKey: 'Token price for cache reads.',
    placeholder: '0.3',
  },
  {
    key: 'createCache',
    titleKey: 'Cache write price',
    descriptionKey: 'Token price for creating cache entries.',
    placeholder: '3.75',
  },
  {
    key: 'image',
    titleKey: 'Image input price',
    descriptionKey: 'Token price for image input.',
    placeholder: '2.5',
  },
  {
    key: 'audioInput',
    titleKey: 'Audio input price',
    descriptionKey: 'Token price for audio input.',
    placeholder: '3.81',
  },
  {
    key: 'audioOutput',
    titleKey: 'Audio output price',
    descriptionKey: 'Token price for audio output.',
    placeholder: '15.11',
  },
]

export function hasValue(value: unknown): boolean {
  return (
    value !== '' && value !== null && value !== undefined && value !== false
  )
}

export function toNumberOrNull(value: unknown): number | null {
  if (!hasValue(value) && value !== 0) return null
  const num = Number(value)
  return Number.isFinite(num) ? num : null
}

function ratioToBasePrice(ratio: unknown): string {
  const num = toNumberOrNull(ratio)
  if (num === null) return ''
  return formatPricingNumber(num * 2)
}

function deriveLanePrice(
  ratio: unknown,
  denominator: unknown,
  fallback = ''
): string {
  const ratioNumber = toNumberOrNull(ratio)
  const denominatorNumber = toNumberOrNull(denominator)
  if (ratioNumber === null || denominatorNumber === null) return fallback
  return formatPricingNumber(ratioNumber * denominatorNumber)
}

export function createInitialLaneState(data?: ModelRatioData | null) {
  if (!data) {
    return {
      promptPrice: '',
      prices: { ...EMPTY_LANE_PRICES },
      enabled: { ...EMPTY_LANE_ENABLED },
    }
  }

  const promptPrice = ratioToBasePrice(data.ratio)
  const audioInputPrice = deriveLanePrice(data.audioRatio, promptPrice)
  const prices: Record<LaneKey, string> = {
    completion: deriveLanePrice(data.completionRatio, promptPrice),
    cache: deriveLanePrice(data.cacheRatio, promptPrice),
    createCache: deriveLanePrice(data.createCacheRatio, promptPrice),
    image: deriveLanePrice(data.imageRatio, promptPrice),
    audioInput: audioInputPrice,
    audioOutput: deriveLanePrice(data.audioCompletionRatio, audioInputPrice),
  }

  return {
    promptPrice,
    prices,
    enabled: {
      completion: hasValue(data.completionRatio),
      cache: hasValue(data.cacheRatio),
      createCache: hasValue(data.createCacheRatio),
      image: hasValue(data.imageRatio),
      audioInput: hasValue(data.audioRatio),
      audioOutput: hasValue(data.audioCompletionRatio),
    },
  }
}

export function buildPreviewRows(
  values: ModelPricingFormValues,
  mode: PricingMode,
  billingExpr: string,
  requestRuleExpr: string,
  promptPrice: string,
  lanePrices: Record<LaneKey, string>,
  laneEnabled: Record<LaneKey, boolean>,
  t: (key: string) => string,
  display: PriceDisplay
): PreviewRow[] {
  if (mode === 'tiered_expr') {
    const effectiveExpr = combineBillingExpr(billingExpr, requestRuleExpr)
    let previewExpr = effectiveExpr
    if (previewExpr && display.rate > 0 && display.rate !== 1) {
      previewExpr = scaleExprPrices(previewExpr, display.rate)
    }
    return [
      { key: 'mode', label: 'BillingMode', value: 'tiered_expr' },
      {
        key: 'expr',
        label: t('Expression'),
        value: previewExpr || t('Empty'),
        multiline: true,
      },
    ]
  }

  if (mode === 'per-request') {
    return [
      {
        key: 'price',
        label: 'ModelPrice',
        value: values.price
          ? `${display.symbol}${display.toDisplay(values.price)}`
          : t('Empty'),
      },
    ]
  }

  if (mode === 'per-duration') {
    const rows: PreviewRow[] = DURATION_RESOLUTION_KEYS.map((key) => {
      const durationPrice = values[DURATION_PRICE_FIELD_BY_KEY[key]]
      return {
        key: `duration-${key}`,
        label: t(durationResolutionTitleKeys[key]),
        value: durationPrice
          ? `${display.symbol}${display.toDisplay(durationPrice)}`
          : t('Empty'),
      }
    })
    DURATION_RESOLUTION_KEYS.forEach((key) => {
      const refPrice = values[DURATION_PRICE_REF_FIELD_BY_KEY[key]]
      if (!refPrice) return
      rows.push({
        key: `duration-ref-${key}`,
        label: `${t('With reference video')} · ${t(durationResolutionTitleKeys[key])}`,
        value: `${display.symbol}${display.toDisplay(refPrice)}`,
      })
    })
    return rows.length > 0
      ? rows
      : [
          {
            key: 'durationPrice',
            label: t('Duration price'),
            value: t('Empty'),
          },
        ]
  }

  if (mode === 'video-token') {
    const rows: PreviewRow[] = DURATION_RESOLUTION_KEYS.map((key) => {
      const tokenPrice = values[TOKEN_PRICE_FIELD_BY_KEY[key]]
      return {
        key: `token-${key}`,
        label: t(tokenResolutionTitleKeys[key]),
        value: tokenPrice
          ? `${display.symbol}${display.toDisplay(tokenPrice)}`
          : t('Empty'),
      }
    })
    DURATION_RESOLUTION_KEYS.forEach((key) => {
      const refPrice = values[TOKEN_PRICE_REF_FIELD_BY_KEY[key]]
      if (!refPrice) return
      rows.push({
        key: `token-ref-${key}`,
        label: `${t('With reference video')} · ${t(tokenResolutionTitleKeys[key])}`,
        value: `${display.symbol}${display.toDisplay(refPrice)}`,
      })
    })
    return rows
  }

  return [
    {
      key: 'inputPrice',
      label: t('Input price'),
      value: promptPrice
        ? `${display.symbol}${display.toDisplay(promptPrice)}`
        : t('Empty'),
    },
    {
      key: 'completion',
      label: t('Completion price'),
      value:
        laneEnabled.completion && lanePrices.completion
          ? `${display.symbol}${display.toDisplay(lanePrices.completion)}`
          : t('Empty'),
    },
    {
      key: 'cache',
      label: t('Cache read price'),
      value:
        laneEnabled.cache && lanePrices.cache
          ? `${display.symbol}${display.toDisplay(lanePrices.cache)}`
          : t('Empty'),
    },
    {
      key: 'createCache',
      label: t('Cache write price'),
      value:
        laneEnabled.createCache && lanePrices.createCache
          ? `${display.symbol}${display.toDisplay(lanePrices.createCache)}`
          : t('Empty'),
    },
    {
      key: 'image',
      label: t('Image input price'),
      value:
        laneEnabled.image && lanePrices.image
          ? `${display.symbol}${display.toDisplay(lanePrices.image)}`
          : t('Empty'),
    },
    {
      key: 'audio',
      label: t('Audio input price'),
      value:
        laneEnabled.audioInput && lanePrices.audioInput
          ? `${display.symbol}${display.toDisplay(lanePrices.audioInput)}`
          : t('Empty'),
    },
    {
      key: 'audioCompletion',
      label: t('Audio output price'),
      value:
        laneEnabled.audioOutput && lanePrices.audioOutput
          ? `${display.symbol}${display.toDisplay(lanePrices.audioOutput)}`
          : t('Empty'),
    },
  ]
}
