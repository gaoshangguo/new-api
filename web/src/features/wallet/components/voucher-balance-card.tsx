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
import { TicketPercent } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Card, CardContent } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Skeleton } from '@/components/ui/skeleton'
import { formatQuota, formatTimestamp } from '@/lib/format'

import {
  getMyVouchers,
  getMyVoucherSummary,
  VOUCHER_SELF_QUERY_KEY,
  VOUCHER_SUMMARY_QUERY_KEY,
} from '../../voucher/api'

const VOUCHER_STATUS_TONE: Record<
  string,
  'success' | 'warning' | 'danger' | 'neutral'
> = {
  active: 'success',
  exhausted: 'neutral',
  expired: 'danger',
  revoked: 'danger',
}

export function VoucherBalanceCard() {
  const { t } = useTranslation()
  const summaryQuery = useQuery({
    queryKey: VOUCHER_SUMMARY_QUERY_KEY,
    queryFn: getMyVoucherSummary,
    staleTime: 60 * 1000,
  })
  const vouchersQuery = useQuery({
    queryKey: VOUCHER_SELF_QUERY_KEY,
    queryFn: getMyVouchers,
    staleTime: 60 * 1000,
  })

  if (summaryQuery.isLoading) {
    return (
      <Card data-card-hover='false' className='bg-muted/20 py-0'>
        <CardContent className='grid gap-4 p-3 sm:p-4 lg:grid-cols-[minmax(220px,1fr)_minmax(240px,1fr)] lg:items-center'>
          <Skeleton className='h-12 rounded-lg' />
          <Skeleton className='h-10 rounded-lg' />
        </CardContent>
      </Card>
    )
  }

  const summary = summaryQuery.data
  const vouchers = vouchersQuery.data ?? []
  // Most accounts never receive a rebate voucher. Rendering an all-zero card for
  // them is noise, so the section only appears once the account has voucher
  // history (any status), which keeps exhausted and expired vouchers visible.
  const hasVoucherHistory =
    vouchers.length > 0 ||
    (summary?.used_quota ?? 0) > 0 ||
    (summary?.expired_quota ?? 0) > 0
  if (!hasVoucherHistory) return null

  return (
    <Card data-card-hover='false' className='bg-muted/20 py-0'>
      <CardContent className='grid gap-3 p-3 sm:gap-4 sm:p-4 lg:grid-cols-[minmax(200px,1fr)_minmax(260px,1.1fr)] lg:items-start'>
        <div className='flex min-w-0 items-center gap-2.5'>
          <IconBadge tone='chart-2'>
            <TicketPercent />
          </IconBadge>
          <div className='min-w-0'>
            <h3 className='truncate text-sm font-semibold'>
              {t('Rebate vouchers')}
            </h3>
            <p className='text-muted-foreground line-clamp-2 text-xs'>
              {t(
                'Vouchers are spent before your cash balance and never count toward settlement amounts.'
              )}
            </p>
          </div>
        </div>

        <div className='flex flex-col gap-2'>
          <div className='grid grid-cols-3 gap-1.5 text-center'>
            {[
              [t('Available'), formatQuota(summary?.available_quota ?? 0)],
              [t('Used'), formatQuota(summary?.used_quota ?? 0)],
              [t('Expired'), formatQuota(summary?.expired_quota ?? 0)],
            ].map(([label, value]) => (
              <div key={label}>
                <div className='text-muted-foreground truncate text-[10px] font-medium tracking-wider uppercase'>
                  {label}
                </div>
                <div className='mt-0.5 truncate text-sm font-semibold tabular-nums'>
                  {value}
                </div>
              </div>
            ))}
          </div>

          {vouchers.length === 0 ? (
            <p className='text-muted-foreground text-xs'>
              {t('No vouchers issued yet.')}
            </p>
          ) : (
            <div className='flex flex-col divide-y rounded-lg border'>
              {vouchers.slice(0, 5).map((voucher) => (
                <div
                  key={voucher.id}
                  className='flex items-center justify-between gap-2 px-2.5 py-2'
                >
                  <div className='min-w-0'>
                    <div className='truncate text-xs font-medium tabular-nums'>
                      {formatQuota(voucher.remaining_quota)} /{' '}
                      {formatQuota(voucher.amount_quota)}
                    </div>
                    <div className='text-muted-foreground truncate text-[11px]'>
                      {t('Expires')} {formatTimestamp(voucher.expires_at)}
                    </div>
                  </div>
                  <StatusBadge
                    label={t(voucher.status)}
                    variant={VOUCHER_STATUS_TONE[voucher.status] ?? 'neutral'}
                    copyable={false}
                  />
                </div>
              ))}
            </div>
          )}
          <p className='text-muted-foreground text-[11px]'>
            {t('Only project tokens can spend vouchers.')}
          </p>
        </div>
      </CardContent>
    </Card>
  )
}
