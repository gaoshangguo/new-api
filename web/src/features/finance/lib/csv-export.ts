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

/**
 * Counts the data rows of a CSV file written by the finance export endpoints.
 *
 * A record terminator inside a quoted field (the note/reason columns can contain
 * newlines) does not end a record, so a plain line count would overstate the
 * rows. The header row is excluded from the result.
 */
export function countCSVRows(csv: string): number {
  if (csv === '') return 0
  const content = csv.charCodeAt(0) === 0xfeff ? csv.slice(1) : csv
  let records = 0
  let inQuotes = false
  for (let index = 0; index < content.length; index += 1) {
    const char = content[index]
    if (char === '"') {
      // A doubled quote inside a quoted field is an escaped literal quote.
      if (inQuotes && content[index + 1] === '"') {
        index += 1
      } else {
        inQuotes = !inQuotes
      }
      continue
    }
    if (char === '\n' && !inQuotes) records += 1
  }
  if (!content.endsWith('\n')) records += 1
  return Math.max(records - 1, 0)
}

/**
 * Reads an export response and returns its row count.
 *
 * A rejected export answers with HTTP 200 and a JSON body (the codebase reports
 * failures in the body, not the status), so the payload is validated here:
 * otherwise a failure would be counted as "0 rows" and the user would be told
 * that nothing matched the filters instead of seeing the real error.
 */
export async function readExportedCSVRowCount(blob: Blob): Promise<number> {
  const text = await blob.text()
  const looksLikeJSON =
    blob.type.includes('json') || text.trimStart().startsWith('{')
  if (looksLikeJSON) {
    let message = ''
    try {
      const payload = JSON.parse(text) as { message?: unknown }
      if (typeof payload.message === 'string') message = payload.message
    } catch {
      // A malformed body still means the export did not produce a CSV.
    }
    throw new Error(message)
  }
  return countCSVRows(text)
}
