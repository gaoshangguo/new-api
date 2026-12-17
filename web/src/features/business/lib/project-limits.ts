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

// The backend accepts both a bare array and a wrapped allow-list
// ({"models": [...]} / {"channels": [...]}). The console always writes the
// wrapped form so a stored value is self-describing, but reading tolerates
// either shape so hand-edited or legacy configuration still renders.

const MODEL_WRAPPER_KEYS = ['models', 'allowed_models']
const CHANNEL_WRAPPER_KEYS = ['channels', 'allowed_channels']

function safeParse(raw: string): unknown {
  const trimmed = raw.trim()
  if (!trimmed) return []
  try {
    return JSON.parse(trimmed) as unknown
  } catch {
    // An invalid configuration is surfaced as "no entries" rather than thrown:
    // the runtime rejects it separately, and the editor must stay usable.
    return []
  }
}

function readStringList(value: unknown, wrapperKeys: string[]): string[] {
  if (Array.isArray(value)) {
    return value
      .filter((item): item is string => typeof item === 'string')
      .map((item) => item.trim())
      .filter(Boolean)
  }
  if (value && typeof value === 'object') {
    const record = value as Record<string, unknown>
    for (const key of wrapperKeys) {
      if (key in record) return readStringList(record[key], wrapperKeys)
    }
  }
  return []
}

function readNumberList(value: unknown, wrapperKeys: string[]): number[] {
  if (Array.isArray(value)) {
    return value
      .map((item) => (typeof item === 'string' ? Number(item) : item))
      .filter((item): item is number => Number.isInteger(item) && item > 0)
  }
  if (value && typeof value === 'object') {
    const record = value as Record<string, unknown>
    for (const key of wrapperKeys) {
      if (key in record) return readNumberList(record[key], wrapperKeys)
    }
  }
  return []
}

export function parseModelLimits(raw: string): string[] {
  return [...new Set(readStringList(safeParse(raw), MODEL_WRAPPER_KEYS))]
}

export function parseChannelLimits(raw: string): number[] {
  return [...new Set(readNumberList(safeParse(raw), CHANNEL_WRAPPER_KEYS))]
}

export function formatModelLimits(values: string[]): string {
  const cleaned = [...new Set(values.map((value) => value.trim()))].filter(
    Boolean
  )
  return JSON.stringify({ models: cleaned })
}

export function formatChannelLimits(values: number[]): string {
  const cleaned = [
    ...new Set(values.filter((value) => Number.isInteger(value) && value > 0)),
  ]
  return JSON.stringify({ channels: cleaned })
}

// An empty allow-list must serialize to a blank configuration: the backend reads
// an empty wrapper as "nothing is allowed", while a blank value means "no
// restriction". Writing the wrapper form here would silently lock the project.
export function serializeModelLimits(values: string[]): string {
  return values.length === 0 ? '[]' : formatModelLimits(values)
}

export function serializeChannelLimits(values: number[]): string {
  return values.length === 0 ? '[]' : formatChannelLimits(values)
}
