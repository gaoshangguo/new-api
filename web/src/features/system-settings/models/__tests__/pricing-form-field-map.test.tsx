import fs from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

import { act, renderHook } from '@testing-library/react'
import { useForm } from 'react-hook-form'
import { describe, expect, it } from 'vitest'

import {
  VISUAL_EDITOR_FIELD_BY_OPTION,
  type ModelFormValues,
} from '../model-ratio-form'

const DEFAULTS: ModelFormValues = {
  ModelPrice: '{}',
  ModelRatio: '{}',
  CacheRatio: '{}',
  CreateCacheRatio: '{}',
  CompletionRatio: '{}',
  ImageRatio: '{}',
  AudioRatio: '{}',
  AudioCompletionRatio: '{}',
  ExposeRatioEnabled: false,
  BillingMode: '{}',
  BillingExpr: '{}',
  BillingDurationPrice: '{}',
  BillingTokenPrice: '{}',
  BillingDurationPriceRef: '{}',
  BillingTokenPriceRef: '{}',
}

/**
 * Reads the option keys the visual editor actually emits. A hard-coded list
 * would drift from the editor, which is exactly the failure this guards: a key
 * the editor emits but the form does not map is dropped on save.
 */
async function collectEmittedOptionKeys(): Promise<string[]> {
  const editorPath = path.join(
    path.dirname(fileURLToPath(import.meta.url)),
    '../model-ratio-visual-editor.tsx'
  )
  const source = await fs.readFile(editorPath, 'utf8')
  const keys = new Set<string>()
  const regex = /onChange\(\s*'([^']+)'/g
  let match: RegExpExecArray | null
  while ((match = regex.exec(source)) !== null) {
    keys.add(match[1])
  }
  return [...keys].sort()
}

describe('pricing form option key mapping', () => {
  it('maps every option key the visual editor emits', async () => {
    const emitted = await collectEmittedOptionKeys()
    expect(emitted.length).toBeGreaterThan(0)

    const unmapped = emitted.filter(
      (key) => !VISUAL_EDITOR_FIELD_BY_OPTION.has(key)
    )
    expect(unmapped).toEqual([])
  })

  it('writes reference-video prices into their own form fields', () => {
    const { result } = renderHook(() =>
      useForm<ModelFormValues>({ defaultValues: DEFAULTS })
    )

    act(() => {
      for (const [optionKey, value] of [
        ['billing_setting.billing_duration_price_ref', '{"m":{"1080p":0.045}}'],
        ['billing_setting.billing_token_price_ref', '{"m":{"1080p":1.4}}'],
      ] as const) {
        const field = VISUAL_EDITOR_FIELD_BY_OPTION.get(optionKey)
        expect(field).toBeDefined()
        result.current.setValue(field as keyof ModelFormValues, value, {
          shouldDirty: true,
          shouldValidate: true,
        })
      }
    })

    const values = result.current.getValues() as unknown as Record<
      string,
      unknown
    >
    expect(values.BillingDurationPriceRef).toBe('{"m":{"1080p":0.045}}')
    expect(values.BillingTokenPriceRef).toBe('{"m":{"1080p":1.4}}')
    // A dotted setValue path would have produced this nested object instead.
    expect(values.billing_setting).toBeUndefined()
  })
})
