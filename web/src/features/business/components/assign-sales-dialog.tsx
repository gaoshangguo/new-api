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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import { getSalesAccounts } from '@/features/sales-accounts/api'

type AssignResponse = { success: boolean; message?: string }

/**
 * Assigns the currently selected enterprise to a sales owner without leaving the
 * workbench. Previously this required switching to the customer-assignment page
 * and choosing a sales account before any company could be picked.
 */
export function AssignSalesDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
  companyId: number | null
  companyName: string
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [salesUserId, setSalesUserId] = useState('')
  const [reason, setReason] = useState('')
  const [saving, setSaving] = useState(false)

  const salesQuery = useQuery({
    queryKey: ['business', 'sales-accounts'],
    queryFn: getSalesAccounts,
    enabled: props.open,
    staleTime: 60 * 1000,
  })
  const accounts = (salesQuery.data ?? []).filter(
    (account) => account.status === 1
  )

  const handleSave = async () => {
    if (!props.companyId) return
    const id = Number(salesUserId)
    if (!Number.isInteger(id) || id <= 0) {
      toast.error(t('Select a sales account'))
      return
    }
    if (!reason.trim()) {
      toast.error(t('Reason is required'))
      return
    }
    setSaving(true)
    try {
      const response = await api.post<AssignResponse>(
        '/api/business/companies/assignments/batch',
        {
          company_ids: [props.companyId],
          sales_user_id: id,
          reason: reason.trim(),
        }
      )
      if (!response.data.success) {
        throw new Error(response.data.message || t('Assignment failed'))
      }
      toast.success(t('Sales owner assigned'))
      setSalesUserId('')
      setReason('')
      props.onSaved()
      props.onOpenChange(false)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Assignment failed')
      )
    } finally {
      setSaving(false)
    }
  }

  const renderSalesPicker = () => {
    if (salesQuery.isLoading) {
      return (
        <div className='flex items-center gap-2 text-sm'>
          <Spinner className='size-4' />
          <span className='text-muted-foreground'>{t('Loading...')}</span>
        </div>
      )
    }
    if (accounts.length === 0) {
      return (
        <p className='text-muted-foreground text-sm'>
          {t('No active sales accounts. Create one in Sales accounts first.')}
        </p>
      )
    }
    return (
      <Select
        items={accounts.map((account) => ({
          value: String(account.user_id),
          label: account.display_name || account.username,
        }))}
        value={salesUserId || null}
        onValueChange={(value) => {
          if (value) setSalesUserId(String(value))
        }}
      >
        <SelectTrigger className='w-full'>
          <SelectValue placeholder={t('Select a sales account')} />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {accounts.map((account) => (
              <SelectItem key={account.user_id} value={String(account.user_id)}>
                {account.display_name || account.username}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
    )
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={(open) => {
        if (!open) {
          setSalesUserId('')
          setReason('')
        }
        props.onOpenChange(open)
      }}
      title={t('Assign sales owner')}
      description={t(
        'The sales account gains read access to this customer and its projects.'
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
            {saving ? t('Saving...') : t('Assign')}
          </Button>
        </div>
      }
    >
      <div className='flex flex-col gap-4'>
        <p className='text-muted-foreground text-sm'>{props.companyName}</p>
        <div className='flex flex-col gap-1'>
          <Label>{t('Sales account')}</Label>
          {renderSalesPicker()}
        </div>
        <div className='flex flex-col gap-1'>
          <Label>{t('Reason')} *</Label>
          <Textarea
            value={reason}
            onChange={(event) => setReason(event.currentTarget.value)}
            rows={2}
            placeholder={t('Reason for assignment')}
          />
        </div>
      </div>
    </Dialog>
  )
}
