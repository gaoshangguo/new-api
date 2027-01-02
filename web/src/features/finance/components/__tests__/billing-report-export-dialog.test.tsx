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
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, test, vi } from 'vitest'

import { BillingReportExportDialog } from '../billing-report-export-dialog'
import { defaultBillingReportDates } from '../../lib/billing-report'

const exportFinanceBillingReport = vi.fn()
const exportMyBillingReport = vi.fn()
const exportSalesCustomerBillingReport = vi.fn()
const toastSuccess = vi.fn()
const toastError = vi.fn()

vi.mock('../../api', () => ({
  exportFinanceBillingReport: (...args: unknown[]) =>
    exportFinanceBillingReport(...args),
  exportMyBillingReport: (...args: unknown[]) => exportMyBillingReport(...args),
  exportSalesCustomerBillingReport: (...args: unknown[]) =>
    exportSalesCustomerBillingReport(...args),
}))

vi.mock('sonner', () => ({
  toast: {
    success: (...args: unknown[]) => toastSuccess(...args),
    error: (...args: unknown[]) => toastError(...args),
  },
}))

function renderDialog(source: 'finance' | 'self' | 'sales' = 'finance') {
  return render(
    <BillingReportExportDialog
      open
      onOpenChange={() => {}}
      source={source}
      companyId={source === 'sales' ? 7 : undefined}
      companyName={source === 'sales' ? 'Acme' : undefined}
    />
  )
}

describe('BillingReportExportDialog', () => {
  test('exports the selected report tabs for the chosen finance scope', async () => {
    const user = userEvent.setup()
    exportFinanceBillingReport.mockResolvedValue(
      new Blob(['xlsx'], { type: 'application/octet-stream' })
    )
    const createObjectURL = vi
      .spyOn(URL, 'createObjectURL')
      .mockReturnValue('blob:report')
    const revokeObjectURL = vi
      .spyOn(URL, 'revokeObjectURL')
      .mockImplementation(() => {})
    const anchorClick = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {})
    const dates = defaultBillingReportDates()
    renderDialog()

    await user.click(screen.getByRole('checkbox', { name: 'User bill' }))
    await user.click(
      screen.getByRole('button', { name: 'Export billing report' })
    )

    await waitFor(() =>
      expect(exportFinanceBillingReport).toHaveBeenCalledWith({
        start_date: dates.startDate,
        end_date: dates.endDate,
        report_types: 'company,channel',
        company_id: undefined,
        user_id: undefined,
        channel_id: undefined,
      })
    )
    expect(createObjectURL).toHaveBeenCalled()
    expect(anchorClick).toHaveBeenCalled()
    expect(revokeObjectURL).toHaveBeenCalled()
    expect(toastSuccess).toHaveBeenCalledWith('Billing report exported.')
  })

  test('surfaces a JSON error returned by an export endpoint as a blob', async () => {
    const user = userEvent.setup()
    exportFinanceBillingReport.mockResolvedValue(
      new Blob([JSON.stringify({ message: 'billing report is too large' })], {
        type: 'application/json',
      })
    )
    const createObjectURL = vi.spyOn(URL, 'createObjectURL')
    renderDialog()

    await user.click(
      screen.getByRole('button', { name: 'Export billing report' })
    )

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('billing report is too large')
    )
    expect(createObjectURL).not.toHaveBeenCalled()
  })

  test('hides channel report for customer self export and blocks empty selection', async () => {
    const user = userEvent.setup()
    renderDialog('self')

    expect(
      screen.queryByRole('checkbox', { name: 'Upstream channel bill' })
    ).not.toBeInTheDocument()
    await user.click(screen.getByRole('checkbox', { name: 'User bill' }))
    await user.click(
      screen.getByRole('checkbox', { name: 'Enterprise customer bill' })
    )
    await user.click(
      screen.getByRole('button', { name: 'Export billing report' })
    )

    await waitFor(() =>
      expect(toastError).toHaveBeenCalledWith('Select at least one report')
    )
    expect(exportMyBillingReport).not.toHaveBeenCalled()
  })
})
