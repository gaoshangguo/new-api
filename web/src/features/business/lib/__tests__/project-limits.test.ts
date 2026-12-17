import { describe, expect, it } from 'vitest'

import {
  formatChannelLimits,
  formatModelLimits,
  parseChannelLimits,
  parseModelLimits,
} from '../project-limits'

describe('project limits configuration', () => {
  it('reads both the wrapped and bare allow-list shapes', () => {
    // The backend accepts either shape, so previously saved configuration must
    // still open in the editor instead of silently appearing empty.
    expect(parseModelLimits('{"models":["gpt-4o"]}')).toEqual(['gpt-4o'])
    expect(parseModelLimits('["gpt-4o"]')).toEqual(['gpt-4o'])
    expect(parseModelLimits('{"allowed_models":["gpt-4o"]}')).toEqual(['gpt-4o'])
    expect(parseChannelLimits('{"channels":[3,5]}')).toEqual([3, 5])
    expect(parseChannelLimits('[3,5]')).toEqual([3, 5])
  })

  it('drops empty and malformed entries instead of throwing', () => {
    expect(parseModelLimits('')).toEqual([])
    expect(parseModelLimits('[]')).toEqual([])
    expect(parseModelLimits('not json')).toEqual([])
    expect(parseModelLimits('{"models":["a","","a"]}')).toEqual(['a'])
    expect(parseChannelLimits('{"channels":[0,-1,2]}')).toEqual([2])
  })

  it('writes the self-describing wrapped shape', () => {
    expect(formatModelLimits(['gpt-4o'])).toBe('{"models":["gpt-4o"]}')
    expect(formatChannelLimits([7])).toBe('{"channels":[7]}')
  })

  it('treats every empty shape as no restriction', () => {
    // The console writes an empty list when the operator selects nothing, and
    // the backend reads any config with zero entries as "no restriction". An
    // empty configuration must therefore never be mistaken for deny-all.
    for (const raw of ['', '[]', '{"models":[]}']) {
      expect(parseModelLimits(raw)).toEqual([])
    }
    for (const raw of ['', '[]', '{"channels":[]}']) {
      expect(parseChannelLimits(raw)).toEqual([])
    }
    expect(parseModelLimits(formatModelLimits([]))).toEqual([])
    expect(parseChannelLimits(formatChannelLimits([]))).toEqual([])
  })

  it('round-trips through parse and format', () => {
    const models = ['gpt-4o', 'gpt-4o-mini']
    expect(parseModelLimits(formatModelLimits(models))).toEqual(models)
    const channels = [3, 5]
    expect(parseChannelLimits(formatChannelLimits(channels))).toEqual(channels)
  })
})
