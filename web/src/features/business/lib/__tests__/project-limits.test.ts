import { describe, expect, it } from 'vitest'

import {
  formatChannelLimits,
  formatModelLimits,
  parseChannelLimits,
  parseModelLimits,
  serializeChannelLimits,
  serializeModelLimits,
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

  it('serializes an empty selection as no restriction', () => {
    // An empty wrapper would mean "nothing allowed" at runtime, which would lock
    // every key in the project. Empty must therefore stay a blank configuration.
    expect(serializeModelLimits([])).toBe('[]')
    expect(serializeChannelLimits([])).toBe('[]')
    expect(serializeModelLimits(['gpt-4o'])).toBe('{"models":["gpt-4o"]}')
    expect(serializeChannelLimits([7])).toBe('{"channels":[7]}')
  })

  it('round-trips through parse and serialize', () => {
    const models = ['gpt-4o', 'gpt-4o-mini']
    expect(parseModelLimits(serializeModelLimits(models))).toEqual(models)
    const channels = [3, 5]
    expect(parseChannelLimits(serializeChannelLimits(channels))).toEqual(
      channels
    )
  })
})
