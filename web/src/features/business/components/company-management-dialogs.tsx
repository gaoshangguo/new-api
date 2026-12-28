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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'

import {
  createBusinessCompany,
  getCompanyMembers,
  getSalesCustomerMembers,
  updateBusinessCompany,
  updateCompanyMembers,
  updateSalesCustomerMembers,
} from '../api'
import type { BusinessCompany } from '../types'
import { CompanyUserPicker } from './company-user-picker'

type CompanyForm = {
  name: string
  credit_code: string
  contact_name: string
  contact_email: string
  contact_phone: string
  invoice_remark: string
}

const EMPTY_FORM: CompanyForm = {
  name: '',
  credit_code: '',
  contact_name: '',
  contact_email: '',
  contact_phone: '',
  invoice_remark: '',
}

export function CreateCompanyDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [form, setForm] = useState<CompanyForm>(EMPTY_FORM)
  const [ownerUserIds, setOwnerUserIds] = useState<number[]>([])
  const [memberUserIds, setMemberUserIds] = useState<number[]>([])
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!props.open) return
    setForm(EMPTY_FORM)
    setOwnerUserIds([])
    setMemberUserIds([])
  }, [props.open])

  const setField = (key: keyof CompanyForm, value: string) =>
    setForm((current) => ({ ...current, [key]: value }))

  const handleSave = async () => {
    if (!form.name.trim()) {
      toast.error(t('Company name is required'))
      return
    }
    if (ownerUserIds.length === 0) {
      toast.error(t('Select the customer owner account'))
      return
    }
    setSaving(true)
    try {
      await createBusinessCompany({
        name: form.name.trim(),
        owner_user_id: ownerUserIds[0],
        credit_code: form.credit_code.trim(),
        contact_name: form.contact_name.trim(),
        contact_email: form.contact_email.trim(),
        contact_phone: form.contact_phone.trim(),
        invoice_remark: form.invoice_remark.trim(),
        member_user_ids: memberUserIds,
      })
      toast.success(t('Company created'))
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Failed to save company profile')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Create enterprise customer')}
      description={t(
        'The owner account holds the customer wallet; selected members are bound to this enterprise.'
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
            {saving ? t('Saving...') : t('Create')}
          </Button>
        </div>
      }
    >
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
        <CompanyUserPicker
          label={t('Owner account')}
          multiple={false}
          selectedUserIds={ownerUserIds}
          onSelectedUserIdsChange={setOwnerUserIds}
        />
        <CompanyUserPicker
          label={t('Initial members')}
          ownerUserId={ownerUserIds[0]}
          selectedUserIds={memberUserIds}
          onSelectedUserIdsChange={setMemberUserIds}
        />
      </div>
    </Dialog>
  )
}

// Edits the commercial profile of an existing enterprise. The owner account is
// intentionally not editable: ownership decides whose wallet pays, and the model
// layer rejects ownership changes through a profile update.
export function EditCompanyDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  company: BusinessCompany
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [form, setForm] = useState({
    name: props.company.name,
    credit_code: props.company.credit_code ?? '',
    contact_name: props.company.contact_name ?? '',
    contact_email: props.company.contact_email ?? '',
    contact_phone: props.company.contact_phone ?? '',
    invoice_remark: props.company.invoice_remark ?? '',
  })
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!props.open) return
    setForm({
      name: props.company.name,
      credit_code: props.company.credit_code ?? '',
      contact_name: props.company.contact_name ?? '',
      contact_email: props.company.contact_email ?? '',
      contact_phone: props.company.contact_phone ?? '',
      invoice_remark: props.company.invoice_remark ?? '',
    })
  }, [props.open, props.company])

  const setField = (key: keyof typeof form, value: string) => {
    setForm((current) => ({ ...current, [key]: value }))
  }

  const handleSave = async () => {
    if (!form.name.trim()) {
      toast.error(t('Company name is required'))
      return
    }
    setSaving(true)
    try {
      await updateBusinessCompany(props.company.id, {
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
        error instanceof Error && error.message
          ? error.message
          : t('Save failed')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Edit enterprise customer')}
      description={t(
        'Billing details appear on statements. The wallet owner cannot be changed.'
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
    </Dialog>
  )
}

export function CompanyMembersDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  companyId: number | null
  ownerUserId: number
  companyName: string
  onSaved: () => void
  /**
   * Which authorization path to use. The platform console edits any enterprise
   * through the company endpoints; the sales workspace reaches only the
   * customers assigned to the caller, so it must use the sales-scoped endpoints.
   */
  scope?: 'platform' | 'sales'
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const scope = props.scope ?? 'platform'
  const [memberUserIds, setMemberUserIds] = useState<number[]>([])
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)
  const membersQuery = useQuery({
    queryKey: ['business', 'company-members', scope, props.companyId],
    queryFn: () =>
      scope === 'sales'
        ? getSalesCustomerMembers(props.companyId ?? 0)
        : getCompanyMembers(props.companyId ?? 0),
    enabled: props.open && !!props.companyId,
  })
  // Names arrive with the roster, so preselected chips stay readable even
  // before the operator types a search keyword.
  const knownLabels = useMemo(() => {
    const labels: Record<number, string> = {}
    for (const member of membersQuery.data ?? []) {
      labels[member.user_id] = member.display_name || member.username
    }
    return labels
  }, [membersQuery.data])

  // The sales-scoped roster also returns the owner, so the owner row can be
  // rendered locked without exposing the wallet owner id to the sales client.
  const effectiveOwnerUserId = useMemo(() => {
    if (props.ownerUserId > 0) return props.ownerUserId
    const owner = (membersQuery.data ?? []).find((member) => member.is_owner)
    return owner?.user_id ?? 0
  }, [props.ownerUserId, membersQuery.data])

  useEffect(() => {
    if (!props.open) return
    setReason('')
    setMemberUserIds(
      (membersQuery.data ?? [])
        .filter((member) => !member.is_owner)
        .map((member) => member.user_id)
    )
  }, [props.open, membersQuery.data])

  const handleSave = async () => {
    if (!props.companyId) return
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      const payload = {
        user_ids: memberUserIds,
        reason: reason.trim(),
      }
      if (scope === 'sales') {
        await updateSalesCustomerMembers(props.companyId, payload)
      } else {
        await updateCompanyMembers(props.companyId, payload)
      }
      toast.success(t('Enterprise members updated'))
      // The roster query must be refetched explicitly: the parent callback only
      // refreshes the company list, so the dialog would reopen with stale members.
      void queryClient.invalidateQueries({
        queryKey: ['business', 'company-members', scope, props.companyId],
      })
      void queryClient.invalidateQueries({
        queryKey: ['business', 'user-candidates'],
      })
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Save failed')
      )
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Manage members · {{company}}', { company: props.companyName })}
      description={t(
        'Members are bound to this enterprise only; the owner account is always included.'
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
      <div className='flex flex-col gap-4'>
        {membersQuery.isLoading ? (
          <div className='flex justify-center py-6'>
            <Spinner />
          </div>
        ) : null}
        <CompanyUserPicker
          label={t('Enterprise members')}
          companyId={props.companyId ?? undefined}
          ownerUserId={effectiveOwnerUserId}
          knownLabels={knownLabels}
          selectedUserIds={memberUserIds}
          onSelectedUserIdsChange={setMemberUserIds}
        />
        <div className='flex flex-col gap-1'>
          <Label>{t('Reason')} *</Label>
          <Textarea
            value={reason}
            onChange={(event) => setReason(event.currentTarget.value)}
            rows={2}
            placeholder={t('Reason for change')}
          />
        </div>
      </div>
    </Dialog>
  )
}
