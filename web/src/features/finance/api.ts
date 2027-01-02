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
import { api } from '@/lib/api'

import type {
  ApiResponse,
  BalanceLedger,
  ConsumptionRecord,
  CreateManualCreditPayload,
  ManualCreditList,
  ManualCreditRequest,
} from './types'

const manualCreditsPath = '/api/business/finance/manual-credits'
const financePath = '/api/business/finance'

export async function createManualCreditRequest(
  payload: CreateManualCreditPayload
): Promise<ApiResponse<ManualCreditRequest>> {
  const response = await api.post(manualCreditsPath, payload)
  return response.data
}

export async function approveManualCreditRequest(
  id: number
): Promise<ApiResponse<BalanceLedger>> {
  const response = await api.post(`${manualCreditsPath}/${id}/approve`)
  return response.data
}

export async function approveEscalatedManualCreditRequest(
  id: number,
  reason: string
): Promise<ApiResponse<BalanceLedger>> {
  const response = await api.post(
    `${manualCreditsPath}/${id}/approve-escalation`,
    {
      reason,
    }
  )
  return response.data
}

export async function rejectManualCreditRequest(
  id: number,
  reason: string
): Promise<ApiResponse<ManualCreditRequest>> {
  const response = await api.post(`${manualCreditsPath}/${id}/reject`, {
    reason,
  })
  return response.data
}

export type BalanceLedgerExportFilters = {
  company_id?: number
  user_id?: number
  project_id?: number
  token_id?: number
  entry_type?: string
  model_name?: string
  start_at?: number
  end_at?: number
}

export type FinancePage<T> = {
  items: T[]
  total: number
}

function financePageResult<T>(
  response: ApiResponse<FinancePage<T> | T[]>
): FinancePage<T> {
  if (!response.success) {
    throw new Error(response.message || 'Finance request failed')
  }
  const data = response.data
  if (Array.isArray(data)) return { items: data, total: data.length }
  return { items: data?.items ?? [], total: data?.total ?? 0 }
}

// The ledger and consumption lists are the audit view of the two projections the
// platform writes for enterprise customers. Both are filtered by company so an
// accountant can reconcile one customer without exporting everything.
export async function getBalanceLedgers(
  filters: BalanceLedgerExportFilters,
  page: number,
  pageSize: number
): Promise<FinancePage<BalanceLedger>> {
  const response = await api.get<ApiResponse<FinancePage<BalanceLedger>>>(
    '/api/business/finance/ledger',
    { params: { ...filters, p: page, page_size: pageSize } }
  )
  return financePageResult(response.data)
}

export async function getBusinessConsumptions(
  filters: BalanceLedgerExportFilters,
  page: number,
  pageSize: number
): Promise<FinancePage<ConsumptionRecord>> {
  const response = await api.get<ApiResponse<FinancePage<ConsumptionRecord>>>(
    '/api/business/finance/consumption',
    { params: { ...filters, p: page, page_size: pageSize } }
  )
  return financePageResult(response.data)
}

export type ManualCreditFilters = {
  company_id?: number
  user_id?: number
  project_id?: number
  status?: string
  entry_type?: string
  external_reference?: string
  start_at?: number
  end_at?: number
}

export async function getManualCreditRequestPage(
  filters: ManualCreditFilters,
  page: number,
  pageSize: number
): Promise<FinancePage<ManualCreditRequest>> {
  const response = await api.get<ApiResponse<ManualCreditList>>(
    manualCreditsPath,
    {
      params: { ...filters, p: page, page_size: pageSize },
    }
  )
  if (!response.data.success) {
    throw new Error(
      response.data.message || 'Adjustment request operation failed'
    )
  }
  const data = response.data.data
  if (Array.isArray(data)) return { items: data, total: data.length }
  return {
    items: data?.items ?? data?.records ?? [],
    total: data?.total ?? 0,
  }
}

// Paginated read for the review queue. Kept next to getManualCreditRequestPage
// so the queue and the history view share one request shape.
export async function getPendingManualCreditRequests(
  page: number,
  pageSize: number
): Promise<FinancePage<ManualCreditRequest>> {
  return getManualCreditRequestPage(
    { status: 'pending,pending_escalation' },
    page,
    pageSize
  )
}

// A project budget exception is a budget hold that the settled charge could not
// cover. It fails the project closed until a reviewer resolves it, so the queue
// is a blocker rather than a report.
export type ProjectBudgetReconciliation = {
  id: number
  project_id: number
  project_name: string
  company_id: number
  company_name: string
  user_id: number
  username: string
  token_id: number
  request_id: string
  reserved_quota: number
  status: string
  created_at: number
  updated_at: number
}

export type ProjectBudgetReconciliationFilters = {
  company_id?: number
  project_id?: number
  user_id?: number
  token_id?: number
  request_id?: string
  include_resolved?: boolean
}

export async function getProjectBudgetReconciliations(
  filters: ProjectBudgetReconciliationFilters,
  page: number,
  pageSize: number
): Promise<FinancePage<ProjectBudgetReconciliation>> {
  const response = await api.get<
    ApiResponse<FinancePage<ProjectBudgetReconciliation>>
  >(`${financePath}/budget-reconciliations`, {
    params: { ...filters, p: page, page_size: pageSize },
  })
  return financePageResult(response.data)
}

export async function resolveProjectBudgetReconciliation(
  id: number,
  reason: string
): Promise<ApiResponse<unknown>> {
  const response = await api.post(
    `${financePath}/budget-reconciliations/${id}/resolve`,
    { reason }
  )
  return response.data
}

// A ledger entry cannot be edited, so a wrong one is corrected by filing a
// reversal request that a second user approves.
export async function reverseBalanceLedger(
  ledgerId: number,
  reason: string
): Promise<ApiResponse<ManualCreditRequest>> {
  const response = await api.post(`${financePath}/ledger/${ledgerId}/reverse`, {
    reason,
  })
  return response.data
}

// The opening balance is a zero-delta snapshot that anchors reconciliation from
// the cut-over moment; it is idempotent per company on the backend.
export async function initializeOpeningBalance(
  companyId: number,
  reason: string
): Promise<ApiResponse<BalanceLedger>> {
  const response = await api.post(
    `${financePath}/companies/${companyId}/opening-balance`,
    { reason }
  )
  return response.data
}

export async function exportBalanceLedgers(
  filters: BalanceLedgerExportFilters
): Promise<Blob> {
  const response = await api.get('/api/business/finance/ledger/export', {
    responseType: 'blob',
    params: filters,
  })
  return response.data
}

export async function exportBusinessConsumptions(
  filters: BalanceLedgerExportFilters
): Promise<Blob> {
  const response = await api.get('/api/business/finance/consumption/export', {
    responseType: 'blob',
    params: filters,
  })
  return response.data
}

// 销售导出（P0-20）：强制按归属公司限定，服务端以 company_id 圈定数据范围。
export async function exportSalesCustomerLedgers(
  companyId: number,
  filters: BalanceLedgerExportFilters
): Promise<Blob> {
  const response = await api.get(
    `/api/business/sales/customers/${companyId}/ledger/export`,
    {
      responseType: 'blob',
      params: filters,
    }
  )
  return response.data
}

export async function exportSalesCustomerConsumptions(
  companyId: number,
  filters: BalanceLedgerExportFilters
): Promise<Blob> {
  const response = await api.get(
    `/api/business/sales/customers/${companyId}/consumption/export`,
    {
      responseType: 'blob',
      params: filters,
    }
  )
  return response.data
}

// Distinct model names available for the customer export filters. Only reachable
// through the sales-scoped endpoint so a sales user can never enumerate models
// of customers outside their ownership.
export async function getSalesCustomerExportModelOptions(
  companyId: number
): Promise<string[]> {
  const response = await api.get<{
    success: boolean
    message?: string
    data?: { models?: string[] }
  }>(`/api/business/sales/customers/${companyId}/export-model-options`)
  const body = response.data
  if (!body.success) {
    throw new Error(body.message || 'Failed to load export model options')
  }
  return body.data?.models ?? []
}

export type BillingReportExportParams = {
  start_date: string
  end_date: string
  report_types?: string
  company_id?: number
  user_id?: number
  channel_id?: number
}

export async function exportFinanceBillingReport(
  params: BillingReportExportParams
): Promise<Blob> {
  const response = await api.get(
    '/api/business/finance/billing-report/export',
    {
      responseType: 'blob',
      params,
    }
  )
  return response.data
}

export async function exportMyBillingReport(
  params: BillingReportExportParams
): Promise<Blob> {
  const response = await api.get('/api/business/self/billing-report/export', {
    responseType: 'blob',
    params,
  })
  return response.data
}

export async function exportSalesCustomerBillingReport(
  companyId: number,
  params: BillingReportExportParams
): Promise<Blob> {
  const response = await api.get(
    `/api/business/sales/customers/${companyId}/billing-report/export`,
    {
      responseType: 'blob',
      params,
    }
  )
  return response.data
}
