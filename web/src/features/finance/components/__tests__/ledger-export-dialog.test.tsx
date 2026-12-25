import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, test, vi } from 'vitest'

import { LedgerExportDialog } from '../ledger-export-dialog'

const exportSalesCustomerLedgers = vi.fn()
const exportSalesCustomerConsumptions = vi.fn()
const exportBalanceLedgers = vi.fn()
const exportBusinessConsumptions = vi.fn()
const getSalesCustomerExportModelOptions = vi.fn()

vi.mock('../../api', async () => {
  const actual = await vi.importActual<typeof import('../../api')>('../../api')
  return {
    ...actual,
    exportSalesCustomerLedgers: (...args: unknown[]) =>
      exportSalesCustomerLedgers(...args),
    exportSalesCustomerConsumptions: (...args: unknown[]) =>
      exportSalesCustomerConsumptions(...args),
    exportBalanceLedgers: (...args: unknown[]) => exportBalanceLedgers(...args),
    exportBusinessConsumptions: (...args: unknown[]) =>
      exportBusinessConsumptions(...args),
    getSalesCustomerExportModelOptions: (...args: unknown[]) =>
      getSalesCustomerExportModelOptions(...args),
  }
})

const toastWarning = vi.fn()
const toastSuccess = vi.fn()

vi.mock('sonner', () => ({
  toast: {
    error: vi.fn(),
    warning: (...args: unknown[]) => toastWarning(...args),
    success: (...args: unknown[]) => toastSuccess(...args),
  },
}))

function csvBlob(rows: number): Blob {
  const body = Array.from({ length: rows }, (_, i) => `${i + 1},100,ok\n`).join(
    ''
  )
  return new Blob([`\uFEFFid,amount,note\n${body}`], { type: 'text/csv' })
}

function renderDialog(props: {
  report?: 'ledger' | 'consumption'
  companyId?: number
}) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <LedgerExportDialog
        open
        onOpenChange={() => {}}
        report={props.report ?? 'ledger'}
        companyId={props.companyId}
      />
    </QueryClientProvider>
  )
}

describe('ledger export dialog', () => {
  test('warns when the exported CSV contains only a header', async () => {
    const user = userEvent.setup()
    exportSalesCustomerLedgers.mockResolvedValue(csvBlob(0))
    getSalesCustomerExportModelOptions.mockResolvedValue([])
    renderDialog({ companyId: 3 })

    await user.click(screen.getByRole('button', { name: 'Export ledger' }))

    // A header-only file used to look like a successful export; an empty result
    // must be reported so the user knows the filters matched nothing.
    await waitFor(() =>
      expect(toastWarning).toHaveBeenCalledWith(
        'No records match these filters.'
      )
    )
    expect(exportSalesCustomerLedgers).toHaveBeenCalledWith(
      3,
      expect.anything()
    )
  })

  test('reports the row count of a non-empty export', async () => {
    const user = userEvent.setup()
    exportSalesCustomerConsumptions.mockResolvedValue(csvBlob(3))
    getSalesCustomerExportModelOptions.mockResolvedValue([])
    renderDialog({ companyId: 3, report: 'consumption' })

    await user.click(screen.getByRole('button', { name: 'Export consumption' }))

    await waitFor(() =>
      expect(toastSuccess).toHaveBeenCalledWith('Exported 3 records.')
    )
  })

  test('counts rows correctly when a quoted field contains a newline', async () => {
    const user = userEvent.setup()
    exportBalanceLedgers.mockResolvedValue(
      new Blob(
        ['\uFEFFid,amount,note\n1,100,"line one\nline two"\n2,200,ok\n'],
        {
          type: 'text/csv',
        }
      )
    )
    renderDialog({})

    await user.click(screen.getByRole('button', { name: 'Export ledger' }))

    // Two data records, even though the file has three line breaks.
    await waitFor(() =>
      expect(toastSuccess).toHaveBeenCalledWith('Exported 2 records.')
    )
  })
})
