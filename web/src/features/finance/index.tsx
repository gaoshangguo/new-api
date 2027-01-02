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
import { useQueryClient } from '@tanstack/react-query'
import { Download, FileDown, FileSpreadsheet, Plus, Wallet } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout/components/section-page-layout'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { hasPermission } from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import { USER_ROLE } from '../users/constants'
import {
  FinanceAdjustmentHistory,
  FinanceBudgetReconciliations,
  FinanceConsumptionTable,
  FinanceLedgerTable,
  OpeningBalanceDialog,
} from './components/finance-ledger-panels'
import { BillingReportExportDialog } from './components/billing-report-export-dialog'
import { LedgerExportDialog } from './components/ledger-export-dialog'
import { ManualCreditQueue } from './components/manual-credit-queue'
import { ManualCreditRequestDialog } from './components/manual-credit-request-dialog'
import {
  FINANCE_PERMISSION_ACTIONS,
  FINANCE_MANUAL_CREDIT_QUERY_KEY,
  FINANCE_PERMISSION_RESOURCE,
} from './types'

export function FinanceManualCreditsPage() {
  const { t } = useTranslation()
  const currentUser = useAuthStore((state) => state.auth.user)
  const queryClient = useQueryClient()
  const [isCreateDialogOpen, setIsCreateDialogOpen] = useState(false)
  const [isOpeningBalanceOpen, setIsOpeningBalanceOpen] = useState(false)
  const [isLedgerExportOpen, setIsLedgerExportOpen] = useState(false)
  const [isConsumptionExportOpen, setIsConsumptionExportOpen] = useState(false)
  const [isBillingReportExportOpen, setIsBillingReportExportOpen] =
    useState(false)
  const canCreate = hasPermission(
    currentUser,
    FINANCE_PERMISSION_RESOURCE,
    FINANCE_PERMISSION_ACTIONS.CREATE
  )
  const canApprove = hasPermission(
    currentUser,
    FINANCE_PERMISSION_RESOURCE,
    FINANCE_PERMISSION_ACTIONS.APPROVE
  )
  // Resolving a project budget exception is the backend "update" action, which
  // finance_entry does not have. Without this gate the button renders and then
  // fails on submit.
  const canReconcile = hasPermission(
    currentUser,
    FINANCE_PERMISSION_RESOURCE,
    FINANCE_PERMISSION_ACTIONS.UPDATE
  )
  const canEscalate = currentUser?.role === USER_ROLE.ROOT

  return (
    <>
      <SectionPageLayout fixedContent>
        <SectionPageLayout.Title>
          {t('Balance adjustments')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setIsLedgerExportOpen(true)}
          >
            <Download className='size-4' />
            {t('Export ledger')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setIsConsumptionExportOpen(true)}
          >
            <FileDown className='size-4' />
            {t('Export consumption')}
          </Button>
          <Button
            size='sm'
            variant='outline'
            onClick={() => setIsBillingReportExportOpen(true)}
          >
            <FileSpreadsheet className='size-4' />
            {t('Export billing report')}
          </Button>
          {currentUser?.role === USER_ROLE.ROOT ? (
            <Button
              size='sm'
              variant='outline'
              onClick={() => setIsOpeningBalanceOpen(true)}
            >
              <Wallet className='size-4' />
              {t('Opening balance')}
            </Button>
          ) : null}
          {canCreate ? (
            <Button size='sm' onClick={() => setIsCreateDialogOpen(true)}>
              <Plus className='size-4' />
              {t('Create balance adjustment')}
            </Button>
          ) : null}
        </SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <Tabs defaultValue='pending' className='min-h-0'>
            <TabsList>
              <TabsTrigger value='pending'>{t('Pending review')}</TabsTrigger>
              <TabsTrigger value='history'>
                {t('Adjustment history')}
              </TabsTrigger>
              <TabsTrigger value='ledger'>{t('Ledger')}</TabsTrigger>
              <TabsTrigger value='consumption'>{t('Consumption')}</TabsTrigger>
              <TabsTrigger value='budget'>{t('Budget exceptions')}</TabsTrigger>
            </TabsList>
            <TabsContent value='pending'>
              <ManualCreditQueue
                canApprove={canApprove}
                canEscalate={canEscalate}
              />
            </TabsContent>
            {/* The pending queue only lists open requests, so approved and
                rejected adjustments had no screen at all. */}
            <TabsContent value='history'>
              <FinanceAdjustmentHistory />
            </TabsContent>
            <TabsContent value='ledger'>
              <FinanceLedgerTable canReverse={canCreate} />
            </TabsContent>
            <TabsContent value='consumption'>
              <FinanceConsumptionTable />
            </TabsContent>
            {/* A budget exception blocks every later request on the project, so
                resolving it belongs here instead of staying a hidden endpoint. */}
            <TabsContent value='budget'>
              <FinanceBudgetReconciliations canReconcile={canReconcile} />
            </TabsContent>
          </Tabs>
        </SectionPageLayout.Content>
      </SectionPageLayout>
      {/* SectionPageLayout renders only its four slots and drops anything else,
          so dialogs must live outside it or they never mount. */}
      <ManualCreditRequestDialog
        open={isCreateDialogOpen}
        onOpenChange={setIsCreateDialogOpen}
        onCreated={() => {
          void queryClient.invalidateQueries({
            queryKey: FINANCE_MANUAL_CREDIT_QUERY_KEY,
          })
          void queryClient.invalidateQueries({
            queryKey: ['finance', 'manual-credits', 'history'],
          })
        }}
      />
      <OpeningBalanceDialog
        open={isOpeningBalanceOpen}
        onOpenChange={setIsOpeningBalanceOpen}
        onSaved={() => {
          void queryClient.invalidateQueries({
            queryKey: ['finance', 'ledger'],
          })
        }}
      />
      <LedgerExportDialog
        open={isLedgerExportOpen}
        onOpenChange={setIsLedgerExportOpen}
        report='ledger'
      />
      <LedgerExportDialog
        open={isConsumptionExportOpen}
        onOpenChange={setIsConsumptionExportOpen}
        report='consumption'
      />
      <BillingReportExportDialog
        open={isBillingReportExportOpen}
        onOpenChange={setIsBillingReportExportOpen}
        source='finance'
      />
    </>
  )
}
