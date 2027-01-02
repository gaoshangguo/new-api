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
export type BillingReportType = 'user' | 'company' | 'channel'

export function formatBillingReportDate(date: Date): string {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

export function defaultBillingReportDates(now: Date = new Date()): {
  startDate: string
  endDate: string
} {
  return {
    startDate: formatBillingReportDate(
      new Date(now.getFullYear(), now.getMonth(), 1)
    ),
    endDate: formatBillingReportDate(now),
  }
}

export function buildBillingReportFilename(
  startDate: string,
  endDate: string
): string {
  return `FoxMaas账单报表_${startDate}_${endDate}.xlsx`
}

/**
 * Export endpoints answer errors as JSON even when the client asks for a blob.
 * Reading the JSON body here prevents downloading a corrupt .xlsx and surfaces
 * the real server message instead.
 */
export async function readExportedExcelError(blob: Blob): Promise<Blob> {
  if (!blob.type.toLowerCase().includes('json')) return blob
  let message = ''
  try {
    const text = await blob.text()
    const payload = JSON.parse(text) as { message?: unknown }
    if (typeof payload.message === 'string') message = payload.message
  } catch {
    // A malformed error body still means the export did not produce a workbook.
  }
  throw new Error(message)
}
