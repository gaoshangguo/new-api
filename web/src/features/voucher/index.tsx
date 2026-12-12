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
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { hasPermission } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import { getBusinessCompanies } from '../business/api'
import {
  VOUCHER_GRANT_QUERY_KEY,
  VOUCHER_PERMISSION_ACTIONS,
  VOUCHER_PERMISSION_RESOURCE,
} from './api'
import { StatementPanel } from './components/statement-panel'
import { VoucherGrantDialog } from './components/voucher-grant-dialog'
import { VoucherGrantQueue } from './components/voucher-grant-queue'
import { VoucherListPanel } from './components/voucher-list-panel'

export function VoucherFinancePage() {
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.auth.user)
  const queryClient = useQueryClient()
  const [createOpen, setCreateOpen] = useState(false)
  const canCreate = hasPermission(
    currentUser,
    VOUCHER_PERMISSION_RESOURCE,
    VOUCHER_PERMISSION_ACTIONS.CREATE
  )
  const canApprove = hasPermission(
    currentUser,
    VOUCHER_PERMISSION_RESOURCE,
    VOUCHER_PERMISSION_ACTIONS.APPROVE
  )
  const canRevoke = hasPermission(
    currentUser,
    VOUCHER_PERMISSION_RESOURCE,
    VOUCHER_PERMISSION_ACTIONS.REVOKE
  )
  const companiesQuery = useQuery({
    queryKey: ['business', 'companies'],
    queryFn: getBusinessCompanies,
    staleTime: 60 * 1000,
  })
  const companies = companiesQuery.data ?? []

  return (
    <>
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Rebate vouchers')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          {canCreate ? (
            <Button size='sm' onClick={() => setCreateOpen(true)}>
              <Plus className='size-4' />
              {t('Create voucher grant')}
            </Button>
          ) : null}
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <Tabs defaultValue='grants'>
            <TabsList>
              <TabsTrigger value='grants'>{t('Grant approvals')}</TabsTrigger>
              <TabsTrigger value='vouchers'>
                {t('Customer vouchers')}
              </TabsTrigger>
              <TabsTrigger value='statements'>
                {t('Billing statements')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value='grants'>
              <VoucherGrantQueue canApprove={canApprove} />
            </TabsContent>
            <TabsContent value='vouchers'>
              <VoucherListPanel canRevoke={canRevoke} />
            </TabsContent>
            <TabsContent value='statements'>
              <StatementPanel
                companies={companies}
                canGenerate={canCreate}
                canConfirm={canApprove}
              />
            </TabsContent>
          </Tabs>
        </SectionPageLayout.Content>
      </SectionPageLayout>
      {/* SectionPageLayout renders only its four slots and drops anything else,
          so dialogs must live outside it or they never mount. */}
      <VoucherGrantDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        companies={companies}
        onCreated={() => {
          void queryClient.invalidateQueries({
            queryKey: VOUCHER_GRANT_QUERY_KEY,
          })
        }}
      />
    </>
  )
}
