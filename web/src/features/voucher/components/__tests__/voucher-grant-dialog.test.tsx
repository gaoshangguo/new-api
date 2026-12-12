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

vi.mock('../../api', () => ({
  createVoucherGrant: vi.fn(async () => ({})),
}))

const companies = [{ id: 12, name: 'Acme', owner_user_id: 77 }]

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
// owns the payload contract the backend validates: money as a string,
// upper-case currency, epoch-second expiry, owner as beneficiary.
describe('VoucherGrantDialog', () => {
  beforeEach(() => {
    vi.mocked(createVoucherGrant).mockClear()
  })

  test('submits money, currency and expiry in the shape the API expects', async () => {
    const user = userEvent.setup()
    renderDialog()

    await fillRequiredFields(user)
    await user.type(screen.getByLabelText(/Voucher amount/), '12.5')
    await user.clear(screen.getByLabelText(/Currency/))
    await user.type(screen.getByLabelText(/Currency/), 'cny')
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
      currency: 'CNY',
      external_reference: 'REBATE-2026-01',
      reason: 'Q1 offline rebate',
    })
    expect(payload.expires_at).toBeGreaterThan(Math.floor(Date.now() / 1000))
  })

  test('refuses to submit without an external reference', async () => {
    const user = userEvent.setup()
    renderDialog()

    await fillRequiredFields(user)
    await user.type(screen.getByLabelText(/Voucher amount/), '10')
    await user.type(screen.getByLabelText(/Reason/), 'Q1 offline rebate')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(createVoucherGrant).not.toHaveBeenCalled()
  })

  test('refuses to submit a non-positive amount', async () => {
    const user = userEvent.setup()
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
