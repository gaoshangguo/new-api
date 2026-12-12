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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Spinner } from '@/components/ui/spinner'
import { Textarea } from '@/components/ui/textarea'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  approveVoucherGrant,
  getVoucherGrants,
  rejectVoucherGrant,
  VOUCHER_GRANT_QUERY_KEY,
  type VoucherGrant,
} from '../api'

type VoucherGrantQueueProps = {
  canApprove: boolean
}

const STATUS_TONE: Record<string, 'success' | 'warning' | 'danger' | 'neutral'> =
  {
    pending: 'warning',
    approved: 'success',
    rejected: 'danger',
  }

export function VoucherGrantQueue(props: VoucherGrantQueueProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [rejectCandidate, setRejectCandidate] = useState<VoucherGrant | null>(
    null
  )
  const [rejectReason, setRejectReason] = useState('')

  const grantsQuery = useQuery({
    queryKey: VOUCHER_GRANT_QUERY_KEY,
    queryFn: () => getVoucherGrants({}),
  })

  const invalidate = () => {
    queryClient.invalidateQueries({ queryKey: VOUCHER_GRANT_QUERY_KEY })
  }

  const approveMutation = useMutation({
    mutationFn: (id: number) => approveVoucherGrant(id),
    onSuccess: () => {
      toast.success(t('Voucher grant approved'))
      invalidate()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to approve voucher grant'))
    },
  })

  const rejectMutation = useMutation({
    mutationFn: (payload: { id: number; reason: string }) =>
      rejectVoucherGrant(payload.id, payload.reason),
    onSuccess: () => {
      toast.success(t('Voucher grant rejected'))
      setRejectCandidate(null)
      setRejectReason('')
      invalidate()
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to reject voucher grant'))
    },
  })

  if (grantsQuery.isLoading) {
    return (
      <div className='flex justify-center py-12'>
        <Spinner />
      </div>
    )
  }

  const grants = grantsQuery.data ?? []
  if (grants.length === 0) {
    return (
      <p className='text-muted-foreground py-12 text-center text-sm'>
        {t('No voucher grants yet')}
      </p>
    )
  }

  return (
    <>
      <div className='overflow-hidden rounded-lg border'>
        <table className='w-full text-sm'>
          <thead className='bg-muted/40 text-muted-foreground text-xs uppercase'>
            <tr>
              <th className='px-3 py-2 text-left'>{t('External reference')}</th>
              <th className='px-3 py-2 text-left'>{t('Amount')}</th>
              <th className='px-3 py-2 text-left'>{t('Company')}</th>
              <th className='px-3 py-2 text-left'>{t('Expires')}</th>
              <th className='px-3 py-2 text-left'>{t('Status')}</th>
              <th className='px-3 py-2 text-right'>{t('Actions')}</th>
            </tr>
          </thead>
          <tbody>
            {grants.map((grant) => (
              <tr key={grant.id} className='border-t'>
                <td className='px-3 py-2 font-mono text-xs'>
                  {grant.external_reference}
                </td>
                <td className='px-3 py-2'>
                  <div className='font-medium'>
                    {formatQuota(grant.amount_quota)}
                  </div>
                  <div className='text-muted-foreground text-xs'>
                    {grant.input_amount} {grant.currency}
                  </div>
                </td>
                <td className='px-3 py-2'>#{grant.company_id}</td>
                <td className='px-3 py-2 text-xs'>
                  {grant.expires_at ? formatTimestamp(grant.expires_at) : '-'}
                </td>
                <td className='px-3 py-2'>
                  <StatusBadge
                    label={t(grant.status)}
                    variant={STATUS_TONE[grant.status] ?? 'neutral'}
                    copyable={false}
                  />
                  {grant.status === 'rejected' && grant.rejection_reason ? (
                    <div className='text-destructive mt-1 text-xs'>
                      {grant.rejection_reason}
                    </div>
                  ) : null}
                </td>
                <td className='px-3 py-2'>
                  <div className='flex justify-end gap-2'>
                    {props.canApprove && grant.status === 'pending' ? (
                      <>
                        <Button
                          size='sm'
                          onClick={() => approveMutation.mutate(grant.id)}
                          disabled={approveMutation.isPending}
                        >
                          {t('Approve')}
                        </Button>
                        <Button
                          size='sm'
                          variant='outline'
                          onClick={() => setRejectCandidate(grant)}
                        >
                          {t('Reject')}
                        </Button>
                      </>
                    ) : null}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <Dialog
        open={rejectCandidate !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRejectCandidate(null)
            setRejectReason('')
          }
        }}
        title={t('Reject voucher grant')}
        footer={
          <div className='flex justify-end gap-2'>
            <Button
              variant='outline'
              onClick={() => {
                setRejectCandidate(null)
                setRejectReason('')
              }}
            >
              {t('Cancel')}
            </Button>
            <Button
              onClick={() => {
                if (!rejectCandidate) return
                if (!rejectReason.trim()) {
                  toast.error(t('Rejection reason is required'))
                  return
                }
                rejectMutation.mutate({
                  id: rejectCandidate.id,
                  reason: rejectReason.trim(),
                })
              }}
              disabled={rejectMutation.isPending}
            >
              {t('Reject')}
            </Button>
          </div>
        }
      >
        <div className='flex flex-col gap-2'>
          <Label>{t('Rejection reason')} *</Label>
          <Textarea
            value={rejectReason}
            onChange={(event) => setRejectReason(event.currentTarget.value)}
            rows={3}
          />
        </div>
      </Dialog>
    </>
  )
}
