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
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'

import {
  getSalesCustomerProfile,
  updateSalesCustomerProfile,
} from '../api'
import type { SalesCustomerProfile } from '../types'

const EMPTY_PROFILE: SalesCustomerProfile = {
  id: 0,
  name: '',
  credit_code: '',
  contact_name: '',
  contact_email: '',
  contact_phone: '',
  invoice_remark: '',
}

// Render the body as a helper instead of a nested ternary chain: the lint rule
// rejects nested ternaries and the three states read better as guarded returns.
function renderProfileBody(
  t: (key: string) => string,
  query: { isLoading: boolean; isError: boolean },
  form: SalesCustomerProfile,
  setField: (key: keyof SalesCustomerProfile, value: string) => void
) {
  if (query.isLoading) {
    return (
      <div className='flex justify-center py-6'>
        <Spinner />
      </div>
    )
  }
  if (query.isError) {
    return (
      <p className='text-muted-foreground text-sm'>
        {t('Unable to load the customer profile.')}
      </p>
    )
  }
  return (
    <div className='flex flex-col gap-4'>
      <div className='flex flex-col gap-1'>
        <Label>{t('Company name')} *</Label>
        <Input
          value={form.name}
          onChange={(event) => setField('name', event.currentTarget.value)}
          placeholder={t('Legal entity name')}
        />
      </div>
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-2'>
        <div className='flex flex-col gap-1'>
          <Label>{t('Unified social credit code')}</Label>
          <Input
            value={form.credit_code}
            onChange={(event) =>
              setField('credit_code', event.currentTarget.value)
            }
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Contact name')}</Label>
          <Input
            value={form.contact_name}
            onChange={(event) =>
              setField('contact_name', event.currentTarget.value)
            }
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Contact email')}</Label>
          <Input
            type='email'
            value={form.contact_email}
            onChange={(event) =>
              setField('contact_email', event.currentTarget.value)
            }
          />
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Contact phone')}</Label>
          <Input
            value={form.contact_phone}
            onChange={(event) =>
              setField('contact_phone', event.currentTarget.value)
            }
          />
        </div>
      </div>
      <div className='flex flex-col gap-1'>
        <Label>{t('Invoice remark')}</Label>
        <Textarea
          value={form.invoice_remark}
          onChange={(event) =>
            setField('invoice_remark', event.currentTarget.value)
          }
          rows={2}
        />
      </div>
    </div>
  )
}

/**
 * Lets the assigned sales user maintain the customer's billing profile. The
 * mutation goes to the sales-scoped endpoint so the backend authorizes the
 * active assignment; it never reaches the platform-only company endpoint.
 *
 * Rate limits and the wallet owner are platform controls and stay out of this
 * form, mirroring what the backend accepts.
 */
export function SalesCustomerProfileDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  companyId: number
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [form, setForm] = useState<SalesCustomerProfile>(EMPTY_PROFILE)
  const [saving, setSaving] = useState(false)
  const profileQuery = useQuery({
    queryKey: ['business', 'sales', 'customers', props.companyId, 'profile'],
    queryFn: () => getSalesCustomerProfile(props.companyId),
    enabled: props.open && props.companyId > 0,
  })

  useEffect(() => {
    if (!props.open || !profileQuery.data) return
    setForm(profileQuery.data)
  }, [props.open, profileQuery.data])

  const setField = (key: keyof SalesCustomerProfile, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }

  const handleSave = async () => {
    if (!form.name.trim()) {
      toast.error(t('Company name is required'))
      return
    }
    setSaving(true)
    try {
      await updateSalesCustomerProfile(props.companyId, {
        name: form.name.trim(),
        credit_code: form.credit_code.trim(),
        contact_name: form.contact_name.trim(),
        contact_email: form.contact_email.trim(),
        contact_phone: form.contact_phone.trim(),
        invoice_remark: form.invoice_remark.trim(),
      })
      toast.success(t('Enterprise profile updated'))
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message ? error.message : t('Save failed')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Edit customer profile')}
      description={t(
        'Billing details appear on statements. Rate limits and the wallet owner stay under platform control.'
      )}
      footer={
        <div className='flex justify-end gap-2'>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button type='button' onClick={handleSave} disabled={saving}>
            {saving ? t('Saving...') : t('Save')}
          </Button>
        </div>
      }
    >
      {renderProfileBody(t, profileQuery, form, setField)}
    </Dialog>
  )
}
