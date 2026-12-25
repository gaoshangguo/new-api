import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, test, vi } from 'vitest'

import { CustomerFinancePage } from '..'
import type { BalanceLedgerRecord, ConsumptionRecord } from '../api'

const ledgerRows: BalanceLedgerRecord[] = [
  {
    id: 1,
    project_id: 7,
    token_id: 11,
    amount: 0,
    usage_quota: 1500,
    entry_type: 'consumption',
    balance_after: 0,
    balance_snapshot_available: false,
    created_at: 1700000000,
  },
]

const consumptionRows: ConsumptionRecord[] = [
  {
    id: 1,
    project_id: 7,
    token_id: 11,
    quota: 1500,
    voucher_quota: 0,
    paid_quota: 1500,
    model_name: 'gpt-test',
    created_at: 1700000000,
  },
]

const getMyBalanceLedgers = vi.fn()
const getMyBusinessConsumptions = vi.fn()

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    getMyBalanceLedgers: (...args: unknown[]) => getMyBalanceLedgers(...args),
    getMyBusinessConsumptions: (...args: unknown[]) =>
      getMyBusinessConsumptions(...args),
  }
})

function renderPage() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <QueryClientProvider client={client}>
      <CustomerFinancePage />
    </QueryClientProvider>
  )
}

describe('customer financial details', () => {
  test('renders the usage amount of a consumption ledger row instead of its zero amount', async () => {
    getMyBalanceLedgers.mockResolvedValue({ items: ledgerRows, total: 1 })
    getMyBusinessConsumptions.mockResolvedValue({ items: [], total: 0 })
    renderPage()

    // A consumption ledger row stores amount 0 and carries the charge in
    // usage_quota: the amount cell stays blank while the usage cell shows the
    // charge, so the row is not visually empty.
    const row = await screen.findByRole('row', { name: /Consumption/ })
    const cells = within(row).getAllByRole('cell')
    expect(cells[1]).toHaveTextContent('Consumption')
    expect(cells[4]).toHaveTextContent('-')
    expect(cells[5]).not.toHaveTextContent('-')
    expect(cells[5].textContent?.trim()).not.toBe('')
  })

  test('explains an empty ledger instead of leaving the table area blank', async () => {
    getMyBalanceLedgers.mockResolvedValue({ items: [], total: 0 })
    getMyBusinessConsumptions.mockResolvedValue({ items: [], total: 0 })
    renderPage()

    expect(
      await screen.findByText(
        'The balance ledger records credits, adjustments and the usage of API keys bound to a project.'
      )
    ).toBeInTheDocument()
  })

  test('pages through ledger records and reports the current page', async () => {
    const user = userEvent.setup()
    getMyBalanceLedgers.mockResolvedValue({ items: ledgerRows, total: 60 })
    getMyBusinessConsumptions.mockResolvedValue({ items: [], total: 0 })
    renderPage()

    expect(await screen.findByText('Page 1 of 3')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Next page' }))
    expect(await screen.findByText('Page 2 of 3')).toBeInTheDocument()
    expect(getMyBalanceLedgers).toHaveBeenLastCalledWith({}, 2)
  })

  test('shows a retry action when the ledger request fails', async () => {
    getMyBalanceLedgers.mockRejectedValue(new Error('boom'))
    getMyBusinessConsumptions.mockResolvedValue({ items: [], total: 0 })
    renderPage()

    expect(
      await screen.findByRole('button', { name: 'Retry' })
    ).toBeInTheDocument()
  })

  test('shows consumption rows from the consumption endpoint', async () => {
    const user = userEvent.setup()
    getMyBalanceLedgers.mockResolvedValue({ items: [], total: 0 })
    getMyBusinessConsumptions.mockResolvedValue({
      items: consumptionRows,
      total: 1,
    })
    renderPage()

    await user.click(await screen.findByRole('tab', { name: 'Consumption' }))
    expect(await screen.findByText('gpt-test')).toBeInTheDocument()
  })
})
