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
import { RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  getUserVouchers,
  revokeUserVoucher,
  VOUCHER_QUERY_KEY,
  type UserVoucher,
} from '../api'

const STATUS_TONE: Record<string, 'success' | 'warning' | 'danger' | 'neutral'> =
  {
    active: 'success',
    exhausted: 'neutral',
    expired: 'danger',
    revoked: 'danger',
  }

export function VoucherListPanel(props: { canRevoke: boolean }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [revokeCandidate, setRevokeCandidate] = useState<UserVoucher | null>(
    null
  )
  const [revokeReason, setRevokeReason] = useState('')

  const vouchersQuery = useQuery({
    queryKey: VOUCHER_QUERY_KEY,
    queryFn: () => getUserVouchers({}),
  })

  const revokeMutation = useMutation({
    mutationFn: (payload: { id: number; reason: string }) =>
      revokeUserVoucher(payload.id, payload.reason),
    onSuccess: () => {
      toast.success(t('Voucher revoked'))
      setRevokeCandidate(null)
      setRevokeReason('')
      void queryClient.invalidateQueries({ queryKey: VOUCHER_QUERY_KEY })
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to revoke voucher'))
    },
  })

  const vouchers = vouchersQuery.data ?? []

  return (
    <>
      <div className='mb-3 flex items-center justify-end'>
        <Button
          type='button'
          size='icon-sm'
          variant='ghost'
          onClick={() => void vouchersQuery.refetch()}
          disabled={vouchersQuery.isFetching}
          aria-label={t('Refresh')}
        >
          <RefreshCw
            className={vouchersQuery.isFetching ? 'animate-spin' : undefined}
          />
        </Button>
      </div>

      {vouchersQuery.isLoading && (
        <div className='space-y-3'>
          {[0, 1, 2].map((index) => (
            <Skeleton key={index} className='h-10 w-full' />
          ))}
        </div>
      )}

      {!vouchersQuery.isLoading && vouchers.length === 0 && (
        <Empty className='min-h-56 border-0'>
          <EmptyHeader>
            <EmptyTitle>{t('No vouchers issued yet.')}</EmptyTitle>
            <EmptyDescription>
              {t(
                'Approved voucher grants create vouchers here for the enterprise owner.'
              )}
            </EmptyDescription>
          </EmptyHeader>
        </Empty>
      )}

      {!vouchersQuery.isLoading && vouchers.length > 0 && (
        <div className='overflow-x-auto rounded-lg border'>
          <Table aria-label={t('Customer vouchers')}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Voucher ID')}</TableHead>
                <TableHead>{t('Company')}</TableHead>
                <TableHead>{t('Beneficiary')}</TableHead>
                <TableHead>{t('Granted')}</TableHead>
                <TableHead>{t('Remaining')}</TableHead>
                <TableHead>{t('Used')}</TableHead>
                <TableHead>{t('Expires')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead className='text-right'>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {vouchers.map((voucher) => (
                <TableRow key={voucher.id}>
                  <TableCell className='font-mono text-xs'>{voucher.id}</TableCell>
                  <TableCell>#{voucher.company_id}</TableCell>
                  <TableCell>#{voucher.user_id}</TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(voucher.amount_quota)}
                  </TableCell>
                  <TableCell className='font-medium tabular-nums'>
                    {formatQuota(voucher.remaining_quota)}
                  </TableCell>
                  <TableCell className='tabular-nums'>
                    {formatQuota(voucher.used_quota)}
                  </TableCell>
                  <TableCell className='text-xs'>
                    {formatTimestamp(voucher.expires_at)}
                  </TableCell>
                  <TableCell>
                    <StatusBadge
                      label={t(voucher.status)}
                      variant={STATUS_TONE[voucher.status] ?? 'neutral'}
                      copyable={false}
                    />
                  </TableCell>
                  <TableCell>
                    <div className='flex justify-end'>
                      {props.canRevoke && voucher.status === 'active' ? (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          onClick={() => setRevokeCandidate(voucher)}
                        >
                          {t('Revoke')}
                        </Button>
                      ) : null}
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <Dialog
        open={revokeCandidate !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRevokeCandidate(null)
            setRevokeReason('')
          }
        }}
        title={t('Revoke voucher')}
        description={t(
          'Revoking keeps the remaining amount recorded for audit and can never restore an expired voucher.'
        )}
        footer={
          <div className='flex justify-end gap-2'>
            <Button
              variant='outline'
              onClick={() => {
                setRevokeCandidate(null)
                setRevokeReason('')
              }}
            >
              {t('Cancel')}
            </Button>
            <Button
              variant='destructive'
              onClick={() => {
                if (!revokeCandidate) return
                if (!revokeReason.trim()) {
                  toast.error(t('Revocation reason is required'))
                  return
                }
                revokeMutation.mutate({
                  id: revokeCandidate.id,
                  reason: revokeReason.trim(),
                })
              }}
              disabled={revokeMutation.isPending}
            >
              {t('Revoke')}
            </Button>
          </div>
        }
      >
        <div className='flex flex-col gap-2'>
          <Label>{t('Revocation reason')} *</Label>
          <Textarea
            value={revokeReason}
            onChange={(event) => setRevokeReason(event.currentTarget.value)}
            rows={3}
          />
        </div>
      </Dialog>
    </>
  )
}
