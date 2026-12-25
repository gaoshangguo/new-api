import { describe, expect, test } from 'vitest'

import { countCSVRows, readExportedCSVRowCount } from '../csv-export'

function csvBlob(text: string, type = 'text/csv'): Blob {
  return new Blob([text], { type })
}

describe('countCSVRows', () => {
  test('header only with trailing newline counts zero', () => {
    expect(countCSVRows('id,a\n')).toBe(0)
  })

  test('header plus two records counts two', () => {
    expect(countCSVRows('\uFEFFid,a\n1,x\n2,y\n')).toBe(2)
  })

  test('a quoted field containing newlines still counts one record', () => {
    // The note/reason columns can carry multi-line text; counting line breaks
    // would report a phantom extra row.
    expect(countCSVRows('id,note\n1,"a\nb"\n')).toBe(1)
  })

  test('escaped quotes inside a quoted field do not open a new record', () => {
    expect(countCSVRows('id,note\n1,"say ""hi"""\n2,ok\n')).toBe(2)
  })
})

describe('readExportedCSVRowCount', () => {
  test('returns the row count of a CSV payload', async () => {
    await expect(
      readExportedCSVRowCount(csvBlob('\uFEFFid,a\n1,x\n'))
    ).resolves.toBe(1)
  })

  test('rejects a JSON error body instead of reporting zero rows', async () => {
    // Export failures answer with HTTP 200 + JSON, so the caller must surface the
    // backend message rather than claim the filters matched nothing (and must not
    // save the error text as a "ledger" file).
    await expect(
      readExportedCSVRowCount(
        csvBlob('{"message":"invalid project_id","success":false}', 'application/json')
      )
    ).rejects.toThrow('invalid project_id')
  })

  test('detects a JSON body even without a JSON content type', async () => {
    await expect(
      readExportedCSVRowCount(
        csvBlob('{"message":"customer is outside your assigned scope","success":false}')
      )
    ).rejects.toThrow('customer is outside your assigned scope')
  })
})
