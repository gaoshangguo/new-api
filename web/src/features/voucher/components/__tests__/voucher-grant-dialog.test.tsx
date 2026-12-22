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
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, test, vi } from 'vitest'

import { createVoucherGrant } from '../../api'
import { VoucherGrantDialog } from '../voucher-grant-dialog'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

vi.mock('../../api', () => ({
  createVoucherGrant: vi.fn(async () => ({})),
}))

const companies = [{ id: 12, name: 'Acme', owner_user_id: 77 }]

function setDisplayCurrency(type: 'USD' | 'CNY', rate: number) {
  useSystemConfigStore.setState({
    config: {
      ...useSystemConfigStore.getState().config,
      currency: {
        ...DEFAULT_CURRENCY_CONFIG,
        quotaDisplayType: type,
        usdExchangeRate: rate,
      },
    },
  })
}

function renderDialog() {
  return render(
    <VoucherGrantDialog
      open
      onOpenChange={() => undefined}
      companies={companies}
      quotaPerUnit={500000}
      onCreated={() => undefined}
    />
  )
}

async function fillRequiredFields(user: ReturnType<typeof userEvent.setup>) {
  await user.selectOptions(screen.getByLabelText(/Enterprise customer/), '12')
  const expiry = new Date(Date.now() + 30 * 24 * 3600 * 1000)
  const pad = (value: number) => String(value).padStart(2, '0')
  const local = `${expiry.getFullYear()}-${pad(expiry.getMonth() + 1)}-${pad(expiry.getDate())}T${pad(expiry.getHours())}:${pad(expiry.getMinutes())}`
  await user.type(screen.getByLabelText(/Expires/), local)
}

// The dialog is the only place an offline rebate becomes an API call, so it
// owns the payload contract the backend validates: money as a string, the
// currency that was actually entered, epoch-second expiry, owner as
// beneficiary.
describe('VoucherGrantDialog', () => {
  beforeEach(() => {
    vi.mocked(createVoucherGrant).mockClear()
  })

  test('submits money, currency and expiry in the shape the API expects', async () => {
    const user = userEvent.setup()
    setDisplayCurrency('CNY', 7.3)
    renderDialog()

    await fillRequiredFields(user)
    await user.type(screen.getByLabelText(/Voucher amount/), '12.5')
    await user.type(
      screen.getByLabelText(/External reference/),
      'REBATE-2026-01'
    )
    await user.type(screen.getByLabelText(/Reason/), 'Q1 offline rebate')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(createVoucherGrant).toHaveBeenCalledTimes(1)
    const payload = vi.mocked(createVoucherGrant).mock.calls[0][0]
    expect(payload).toMatchObject({
      company_id: 12,
      beneficiary_user_id: 77,
      input_amount: '12.500000',
      // The platform bills in CNY, so an unlabelled entry must be recorded as
      // CNY instead of silently being converted as if it were USD.
      currency: 'CNY',
      external_reference: 'REBATE-2026-01',
      reason: 'Q1 offline rebate',
    })
    expect(payload.expires_at).toBeGreaterThan(Math.floor(Date.now() / 1000))
  })

  test('previews a CNY amount at the configured rate instead of the USD ratio', async () => {
    const user = userEvent.setup()
    setDisplayCurrency('CNY', 7.3)
    renderDialog()

    // ¥730 buys 100 USD of credit, i.e. 100 * 500000 quota, which renders back
    // as ¥730. The wrong (USD-only) conversion would show ¥5,329 — a 7.3x
    // overstatement that hides the overpayment from the operator.
    await user.type(screen.getByLabelText(/Voucher amount/), '730')
    const preview = screen.getByText(/Quota preview/)
    expect(preview).toHaveTextContent('¥730')
    expect(preview).not.toHaveTextContent('5,329')
    expect(preview).toHaveTextContent('68493 quota per currency unit')
  })

  test('refuses to submit without an external reference', async () => {
    const user = userEvent.setup()
    setDisplayCurrency('USD', 1)
    renderDialog()

    await fillRequiredFields(user)
    await user.type(screen.getByLabelText(/Voucher amount/), '10')
    await user.type(screen.getByLabelText(/Reason/), 'Q1 offline rebate')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(createVoucherGrant).not.toHaveBeenCalled()
  })

  test('refuses to submit a non-positive amount', async () => {
    const user = userEvent.setup()
    setDisplayCurrency('USD', 1)
    renderDialog()

    await fillRequiredFields(user)
    await user.type(
      screen.getByLabelText(/External reference/),
      'REBATE-2026-02'
    )
    await user.type(screen.getByLabelText(/Reason/), 'Q1 offline rebate')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(createVoucherGrant).not.toHaveBeenCalled()
  })
})
