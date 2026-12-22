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
along with this program. If not, see <http://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { getCurrencyDisplay } from '@/lib/currency'
import { formatQuota } from '@/lib/format'

import { createVoucherGrant } from '../api'

export type VoucherCompanyOption = {
  id: number
  name: string
  owner_user_id: number
}

// Finance records the rebate in money, so the field must start on the currency
// the platform actually bills in (CNY) instead of a hardcoded dollar default
// that silently mislabels the amount.
function defaultVoucherCurrency(): string {
  const { config } = getCurrencyDisplay()
  if (config.quotaDisplayType === 'CNY') return 'CNY'
  if (config.quotaDisplayType === 'CUSTOM') return 'CUSTOM'
  return 'USD'
}

export function VoucherGrantDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  companies: VoucherCompanyOption[]
  quotaPerUnit?: number
  onCreated: () => void
}) {
  const { t } = useTranslation()
  const { config } = getCurrencyDisplay()
  // The preview must use the quota-per-USD the backend actually applies, not a
  // hardcoded 500000: an admin-configured QuotaPerUnit would otherwise show a
  // preview that disagrees with the quota the grant really issues.
  const quotaPerUnit = props.quotaPerUnit ?? config.quotaPerUnit
  const supportedCurrencies = useMemo(() => {
    const codes = ['CNY', 'USD']
    if (config.quotaDisplayType === 'CUSTOM') codes.push('CUSTOM')
    return codes
  }, [config.quotaDisplayType])
  const currencyLabels: Record<string, string> = {
    CNY: t('CNY (rate {{rate}} CNY = 1 USD credit)', {
      rate: config.usdExchangeRate,
    }),
    USD: 'USD',
    CUSTOM: config.customCurrencySymbol,
  }
  const [companyId, setCompanyId] = useState('')
  const [amount, setAmount] = useState('')
  const [currency, setCurrency] = useState(defaultVoucherCurrency)
  const [externalReference, setExternalReference] = useState('')
  const [reason, setReason] = useState('')
  const [note, setNote] = useState('')
  const [expiresAt, setExpiresAt] = useState('')
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!props.open) return
    setCompanyId('')
    setAmount('')
    setCurrency(defaultVoucherCurrency())
    setExternalReference('')
    setReason('')
    setNote('')
    setExpiresAt('')
  }, [props.open])

  const selectedCompany = props.companies.find(
    (company) => String(company.id) === companyId
  )
  // The backend converts an amount in another currency by the configured rate
  // before turning it into quota, so the preview must apply the same rate.
  // Showing `amount * quotaPerUnit` would display a ¥1000 rebate as 7.3x its
  // real value and hide exactly the mistake this field is meant to catch.
  const currencyRate = useMemo(() => {
    if (currency === 'USD') return 1
    if (currency === 'CNY') return config.usdExchangeRate
    if (currency === 'CUSTOM') return config.customCurrencyExchangeRate
    return 0
  }, [currency, config])
  const quotaPreview = useMemo(() => {
    const parsed = Number(amount)
    if (!Number.isFinite(parsed) || parsed <= 0) return 0
    if (!Number.isFinite(currencyRate) || currencyRate <= 0) return 0
    return Math.round((parsed / currencyRate) * quotaPerUnit)
  }, [amount, currencyRate, quotaPerUnit])
  // One unit of the entered currency is worth quotaPerUnit/rate quota units,
  // so the hint must move with the selected currency instead of always
  // claiming the USD ratio.
  const quotaPerCurrencyUnit = useMemo(() => {
    if (!Number.isFinite(currencyRate) || currencyRate <= 0) return 0
    return Math.round(quotaPerUnit / currencyRate)
  }, [currencyRate, quotaPerUnit])

  const handleSave = async () => {
    if (!selectedCompany) {
      toast.error(t('Select an enterprise customer'))
      return
    }
    const parsedAmount = Number(amount)
    if (!Number.isFinite(parsedAmount) || parsedAmount <= 0) {
      toast.error(t('Enter a valid voucher amount'))
      return
    }
    if (!externalReference.trim()) {
      toast.error(t('External reference is required'))
      return
    }
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    const expiresTimestamp = expiresAt ? Math.floor(new Date(expiresAt).getTime() / 1000) : 0
    if (expiresTimestamp <= Math.floor(Date.now() / 1000)) {
      toast.error(t('Expiry must be in the future'))
      return
    }
    if (quotaPreview <= 0) {
      toast.error(t('The chosen currency has no configured exchange rate'))
      return
    }
    setSaving(true)
    try {
      await createVoucherGrant({
        company_id: selectedCompany.id,
        beneficiary_user_id: selectedCompany.owner_user_id,
        input_amount: parsedAmount.toFixed(6),
        currency,
        external_reference: externalReference.trim(),
        reason: reason.trim(),
        note: note.trim() || undefined,
        expires_at: expiresTimestamp,
      })
      toast.success(t('Voucher grant created'))
      props.onCreated()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to create voucher grant')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Create voucher grant')}
      description={t(
        'Vouchers are an offline rebate. They never add cash balance and never earn further rebates.'
      )}
      footer={
        <div className='flex justify-end gap-2'>
          <Button variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Cancel')}
          </Button>
          <Button onClick={() => void handleSave()} disabled={saving}>
            {saving ? t('Saving...') : t('Create')}
          </Button>
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='voucher-company'>{t('Enterprise customer')} *</Label>
          <select
            id='voucher-company'
            className='border-input bg-background h-9 rounded-md border px-3 text-sm'
            value={companyId}
            onChange={(event) => setCompanyId(event.currentTarget.value)}
          >
            <option value=''>{t('Select an enterprise customer')}</option>
            {props.companies.map((company) => (
              <option key={company.id} value={String(company.id)}>
                {company.name} (#{company.id})
              </option>
            ))}
          </select>
        </div>
        <div className='grid grid-cols-1 gap-3 sm:grid-cols-3'>
          <div className='flex flex-col gap-1 sm:col-span-2'>
            <Label htmlFor='voucher-amount'>{t('Voucher amount')} *</Label>
            <Input
              id='voucher-amount'
              type='number'
              min='0'
              step='0.01'
              value={amount}
              onChange={(event) => setAmount(event.currentTarget.value)}
              placeholder='0.00'
            />
          </div>
          <div className='flex flex-col gap-1'>
            <Label htmlFor='voucher-currency'>{t('Currency')}</Label>
            <select
              id='voucher-currency'
              className='border-input bg-background h-9 rounded-md border px-3 text-sm'
              value={currency}
              onChange={(event) => setCurrency(event.currentTarget.value)}
            >
              {supportedCurrencies.map((code) => (
                <option key={code} value={code}>
                  {currencyLabels[code] ?? code}
                </option>
              ))}
            </select>
          </div>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t('Quota preview: {{quota}}', { quota: formatQuota(quotaPreview) })}
          {' · '}
          {t('{{count}} quota per currency unit', {
            count: quotaPerCurrencyUnit,
          })}
        </p>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='voucher-external-reference'>
            {t('External reference')} *
          </Label>
          <Input
            id='voucher-external-reference'
            value={externalReference}
            onChange={(event) =>
              setExternalReference(event.currentTarget.value)
            }
            placeholder={t('Offline rebate voucher number')}
          />
          <p className='text-muted-foreground text-xs'>
            {t(
              'It is unique: the same offline rebate cannot be entered twice.'
            )}
          </p>
        </div>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='voucher-expires'>{t('Expires')} *</Label>
          <Input
            id='voucher-expires'
            type='datetime-local'
            value={expiresAt}
            onChange={(event) => setExpiresAt(event.currentTarget.value)}
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='voucher-reason'>{t('Reason')} *</Label>
          <Textarea
            id='voucher-reason'
            value={reason}
            onChange={(event) => setReason(event.currentTarget.value)}
            rows={2}
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label htmlFor='voucher-note'>{t('Note')}</Label>
          <Textarea
            id='voucher-note'
            value={note}
            onChange={(event) => setNote(event.currentTarget.value)}
            rows={2}
          />
        </div>
      </div>
    </Dialog>
  )
}
