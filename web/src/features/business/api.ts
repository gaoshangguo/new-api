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

import {
  getBusinessItems,
  type ApiResponse,
  type BusinessAnnouncement,
  type BusinessChannelHealth,
  type BusinessCompany,
  type BusinessOperationsOverview,
  type BusinessPage,
  type BusinessProject,
  type PlatformReadOnlyUser,
  type PlatformReadOnlyLedgerEntry,
  type PlatformReadOnlyConsumption,
  type PlatformReadOnlyAdjustment,
  type BusinessAuditEvent,
  type SalesCustomer,
  type SalesCustomerProfile,
  type SalesCustomerSummary,
  type SalesUsageLog,
  type BusinessFollowUp,
  type SalesProjectReminder,
  type SalesMemberConsumptionSummary,
  type SalesCreditRequest,
  type SalesLedgerEntry,
} from './types'

function responseData<T>(response: ApiResponse<T>): T {
  if (!response.success || response.data === undefined) {
    throw new Error(response.message || 'Business request failed')
  }
  return response.data
}

const LIST_PAGE_SIZE = 100
const LIST_MAX_PAGES = 100

// Pickers (enterprise customer / sales customer) need the full list rather than
// one page: the backend caps page_size at 100, so keep fetching pages until the
// reported total is covered. Without this, companies beyond the first page can
// never be selected.
async function getAllBusinessPageItems<T>(
  url: string
): Promise<T[]> {
  const items: T[] = []
  for (let page = 1; page <= LIST_MAX_PAGES; page++) {
    const response = await api.get<ApiResponse<BusinessPage<T>>>(url, {
      params: { p: page, page_size: LIST_PAGE_SIZE },
    })
    const data = responseData(response.data)
    const pageItems = getBusinessItems(data)
    items.push(...pageItems)
    if (pageItems.length === 0) {
      break
    }
    if (data.total !== undefined && items.length >= data.total) {
      break
    }
  }
  return items
}

export async function getSalesCustomerLogs(
  companyId: number,
  startAt?: number,
  endAt?: number
): Promise<SalesUsageLog[]> {
  const response = await api.get<ApiResponse<BusinessPage<SalesUsageLog>>>(
    `/api/business/sales/customers/${companyId}/logs`,
    { params: { p: 1, page_size: 10, start_at: startAt, end_at: endAt } }
  )
  return getBusinessItems(responseData(response.data))
}

export async function getSalesCustomerLogsPage(
  companyId: number,
  params: {
    p?: number
    page_size?: number
    start_at?: number
    end_at?: number
  }
): Promise<{ items: SalesUsageLog[]; total: number }> {
  const response = await api.get<ApiResponse<BusinessPage<SalesUsageLog>>>(
    `/api/business/sales/customers/${companyId}/logs`,
    { params: { p: 1, page_size: 20, ...params } }
  )
  const data = responseData(response.data)
  return { items: getBusinessItems(data), total: data.total ?? 0 }
}

export async function getSalesCustomerFollowUps(
  companyId: number
): Promise<BusinessFollowUp[]> {
  const response = await api.get<ApiResponse<BusinessPage<BusinessFollowUp>>>(
    `/api/business/sales/customers/${companyId}/follow-ups`,
    { params: { p: 1, page_size: 50 } }
  )
  return getBusinessItems(responseData(response.data))
}

export async function createSalesCustomerFollowUp(
  companyId: number,
  payload: { title: string; note?: string; due_at?: number }
): Promise<BusinessFollowUp> {
  const response = await api.post<ApiResponse<BusinessFollowUp>>(
    `/api/business/sales/customers/${companyId}/follow-ups`,
    payload
  )
  return responseData(response.data)
}

export async function updateSalesCustomerFollowUp(
  followUpId: number,
  payload: {
    title: string
    note?: string
    status: 'open' | 'done'
    due_at?: number
  }
): Promise<BusinessFollowUp> {
  const response = await api.put<ApiResponse<BusinessFollowUp>>(
    `/api/business/sales/follow-ups/${followUpId}`,
    payload
  )
  return responseData(response.data)
}

export async function getSalesCustomerReminders(): Promise<
  SalesProjectReminder[]
> {
  const response = await api.get<
    ApiResponse<BusinessPage<SalesProjectReminder>>
  >('/api/business/sales/reminders', { params: { p: 1, page_size: 50 } })
  return getBusinessItems(responseData(response.data))
}

export async function getBusinessCompanies(): Promise<BusinessCompany[]> {
  return getAllBusinessPageItems<BusinessCompany>('/api/business/companies')
}

export type CompanyUserCandidate = {
  id: number
  username: string
  display_name: string
  email: string
  status: number
  company_id: number
  company_name: string
  is_owner: boolean
  /**
   * True when the candidate owns an enterprise that holds no business data. It
   * may be retired automatically so the account can join this one; without this
   * flag every self-registered account would look unavailable.
   */
  adoptable_placeholder?: boolean
}

export type CompanyMember = {
  user_id: number
  username: string
  display_name: string
  email: string
  status: number
  is_owner: boolean
  created_at: number
}

// Sales-scoped roster: the assigned sales user maintains it, so it only carries
// the identity fields needed to recognise a member.
export type SalesCustomerMember = {
  user_id: number
  username: string
  display_name: string
  is_owner: boolean
  created_at: number
}

export async function getSalesCustomerMembers(
  companyId: number
): Promise<SalesCustomerMember[]> {
  const response = await api.get<ApiResponse<SalesCustomerMember[]>>(
    `/api/business/sales/customers/${companyId}/members`
  )
  return responseData(response.data)
}

export async function updateSalesCustomerMembers(
  companyId: number,
  payload: { user_ids: number[]; reason: string }
): Promise<SalesCustomerMember[]> {
  const response = await api.put<ApiResponse<SalesCustomerMember[]>>(
    `/api/business/sales/customers/${companyId}/members`,
    payload
  )
  return responseData(response.data)
}

export type CreateBusinessCompanyPayload = {
  name: string
  owner_user_id: number
  credit_code?: string
  contact_name?: string
  contact_email?: string
  contact_phone?: string
  invoice_remark?: string
  member_user_ids?: number[]
}

// Owner cannot be changed by a profile update, so the update payload omits it.
export type UpdateBusinessCompanyPayload = {
  name: string
  credit_code?: string
  contact_name?: string
  contact_email?: string
  contact_phone?: string
  invoice_remark?: string
}

export async function searchCompanyUserCandidates(
  keyword: string
): Promise<CompanyUserCandidate[]> {
  const response = await api.get<ApiResponse<CompanyUserCandidate[]>>(
    '/api/business/companies/user-candidates',
    { params: { keyword, limit: 20 } }
  )
  return responseData(response.data)
}

export async function createBusinessCompany(
  payload: CreateBusinessCompanyPayload
): Promise<BusinessCompany> {
  const response = await api.post<ApiResponse<BusinessCompany>>(
    '/api/business/companies',
    payload
  )
  return responseData(response.data)
}

export async function getCompanyMembers(
  companyId: number
): Promise<CompanyMember[]> {
  const response = await api.get<ApiResponse<CompanyMember[]>>(
    `/api/business/companies/${companyId}/members`
  )
  return responseData(response.data)
}

export async function updateBusinessCompany(
  companyId: number,
  payload: UpdateBusinessCompanyPayload
): Promise<BusinessCompany> {
  const response = await api.put<ApiResponse<BusinessCompany>>(
    `/api/business/companies/${companyId}`,
    payload
  )
  return responseData(response.data)
}

export async function updateCompanyMembers(
  companyId: number,
  payload: { user_ids: number[]; reason: string }
): Promise<CompanyMember[]> {
  const response = await api.put<ApiResponse<CompanyMember[]>>(
    `/api/business/companies/${companyId}/members`,
    payload
  )
  return responseData(response.data)
}

export async function getCompanyProjects(
  companyId: number
): Promise<BusinessProject[]> {
  const response = await api.get<ApiResponse<BusinessProject[]>>(
    `/api/business/companies/${companyId}/projects`
  )
  return responseData(response.data)
}

export async function getSalesCustomers(): Promise<SalesCustomer[]> {
  return getAllBusinessPageItems<SalesCustomer>(
    '/api/business/sales/customers'
  )
}

export async function getSalesInvitationCode(): Promise<string> {
  const response = await api.get<ApiResponse<string>>('/api/user/aff')
  return responseData(response.data)
}

export async function getSalesCustomerSummary(
  companyId: number
): Promise<SalesCustomerSummary> {
  const response = await api.get<ApiResponse<SalesCustomerSummary>>(
    `/api/business/sales/customers/${companyId}/summary`
  )
  return responseData(response.data)
}

// The assigned sales user maintains the customer's billing profile. The scope
// is the active assignment, so the console must not send it to the
// platform-only company endpoint.
export async function getSalesCustomerProfile(
  companyId: number
): Promise<SalesCustomerProfile> {
  const response = await api.get<ApiResponse<SalesCustomerProfile>>(
    `/api/business/sales/customers/${companyId}/profile`
  )
  return responseData(response.data)
}

export async function updateSalesCustomerProfile(
  companyId: number,
  payload: UpdateBusinessCompanyPayload
): Promise<SalesCustomerProfile> {
  const response = await api.put<ApiResponse<SalesCustomerProfile>>(
    `/api/business/sales/customers/${companyId}/profile`,
    payload
  )
  return responseData(response.data)
}

export async function getSalesCustomerMemberConsumption(
  companyId: number,
  days = 30
): Promise<SalesMemberConsumptionSummary> {
  const response = await api.get<ApiResponse<SalesMemberConsumptionSummary>>(
    `/api/business/sales/customers/${companyId}/member-consumption`,
    { params: { days } }
  )
  return responseData(response.data)
}

export async function getSalesCustomerCredits(
  companyId: number,
  page: number,
  pageSize: number
): Promise<{ items: SalesCreditRequest[]; total: number }> {
  const response = await api.get<ApiResponse<BusinessPage<SalesCreditRequest>>>(
    `/api/business/sales/customers/${companyId}/credits`,
    { params: { p: page, page_size: pageSize } }
  )
  const data = responseData(response.data)
  return { items: getBusinessItems(data), total: data.total ?? 0 }
}

// Money movements of one assigned customer. The credit-request list only holds
// reviewed adjustments, so the ledger is what actually explains "did they pay?".
export async function getSalesCustomerLedger(
  companyId: number,
  page: number,
  pageSize: number
): Promise<{ items: SalesLedgerEntry[]; total: number }> {
  const response = await api.get<ApiResponse<BusinessPage<SalesLedgerEntry>>>(
    `/api/business/sales/customers/${companyId}/ledger`,
    { params: { p: page, page_size: pageSize } }
  )
  const data = responseData(response.data)
  return { items: getBusinessItems(data), total: data.total ?? 0 }
}

// A sales user files the request; finance still approves it, so this only ever
// creates a pending row inside the caller's assigned customer.
export async function createSalesCustomerCreditRequest(
  companyId: number,
  payload: {
    entry_type: string
    amount: number
    external_reference: string
    reason: string
    note: string
    project_id?: number
  }
): Promise<SalesCreditRequest> {
  const response = await api.post<ApiResponse<SalesCreditRequest>>(
    `/api/business/sales/customers/${companyId}/credits`,
    payload
  )
  return responseData(response.data)
}

export async function getBusinessOperationsOverview(): Promise<BusinessOperationsOverview> {
  const response = await api.get<ApiResponse<BusinessOperationsOverview>>(
    '/api/business/operations/overview'
  )
  return responseData(response.data)
}

export async function getPlatformReadOnlyUsers(): Promise<
  PlatformReadOnlyUser[]
> {
  const response = await api.get<
    ApiResponse<BusinessPage<PlatformReadOnlyUser>>
  >('/api/business/operations/users', { params: { p: 1, page_size: 10 } })
  return getBusinessItems(responseData(response.data))
}

export async function getPlatformReadOnlyLedger(): Promise<
  PlatformReadOnlyLedgerEntry[]
> {
  const response = await api.get<
    ApiResponse<BusinessPage<PlatformReadOnlyLedgerEntry>>
  >('/api/business/operations/ledger', { params: { p: 1, page_size: 10 } })
  return getBusinessItems(responseData(response.data))
}

export async function getPlatformReadOnlyConsumptions(): Promise<
  PlatformReadOnlyConsumption[]
> {
  const response = await api.get<
    ApiResponse<BusinessPage<PlatformReadOnlyConsumption>>
  >('/api/business/operations/consumption', { params: { p: 1, page_size: 10 } })
  return getBusinessItems(responseData(response.data))
}

export async function getPlatformReadOnlyAdjustments(): Promise<
  PlatformReadOnlyAdjustment[]
> {
  const response = await api.get<
    ApiResponse<BusinessPage<PlatformReadOnlyAdjustment>>
  >('/api/business/operations/adjustments', { params: { p: 1, page_size: 10 } })
  return getBusinessItems(responseData(response.data))
}

export async function getBusinessAuditEvents(): Promise<BusinessAuditEvent[]> {
  const response = await api.get<ApiResponse<BusinessPage<BusinessAuditEvent>>>(
    '/api/business/operations/audit',
    { params: { p: 1, page_size: 10 } }
  )
  return getBusinessItems(responseData(response.data))
}

export async function getBusinessChannelHealth(): Promise<
  BusinessChannelHealth[]
> {
  const response = await api.get<ApiResponse<BusinessChannelHealth[]>>(
    '/api/business/operations/channel-health'
  )
  return responseData(response.data)
}

export async function createBusinessProject(
  companyId: number,
  payload: BusinessProjectMutation
) {
  const response = await api.post<ApiResponse<unknown>>(
    '/api/business/projects',
    {
      ...payload,
      company_id: companyId,
    }
  )
  return response.data
}

export async function updateBusinessProject(
  projectId: number,
  payload: BusinessProjectMutation
) {
  const response = await api.put<ApiResponse<unknown>>(
    `/api/business/projects/${projectId}`,
    payload
  )
  return response.data
}

export async function assignBusinessProjectToken(
  projectId: number,
  tokenId: number,
  reason?: string
) {
  const response = await api.post<ApiResponse<unknown>>(
    `/api/business/projects/${projectId}/tokens/${tokenId}`,
    reason ? { reason } : {}
  )
  return response.data
}

export type BusinessProjectSummary = {
  project: unknown
  balance: number
  token_count: number
  consumed_quota: number
  request_count: number
  error_count: number
  alerts: string[]
}

export async function getBusinessProjectSummary(
  projectId: number
): Promise<BusinessProjectSummary | null> {
  const response = await api.get<ApiResponse<BusinessProjectSummary | null>>(
    `/api/business/projects/${projectId}/summary`
  )
  // A deleted project returns data: null rather than an error, so callers must
  // treat "no summary" as a normal state instead of assuming a payload exists.
  return response.data.data ?? null
}

export async function getBusinessProjectTokens(projectId: number) {
  const response = await api.get<
    ApiResponse<Array<{ id: number; name: string }>>
  >(`/api/business/projects/${projectId}/tokens`)
  return response.data.data
}

export type BusinessProjectTokenCandidate = {
  id: number
  name: string
  key: string
  project_id: number
  status: number
}

export async function getBusinessProjectTokenCandidates(projectId: number) {
  const response = await api.get<ApiResponse<BusinessProjectTokenCandidate[]>>(
    `/api/business/projects/${projectId}/token-candidates`
  )
  return response.data.data
}

export async function createBusinessProjectToken(
  projectId: number,
  payload: {
    name: string
    unlimited_quota: boolean
    remain_quota?: number
    expired_time?: number
  }
) {
  const response = await api.post<ApiResponse<unknown>>(
    `/api/business/projects/${projectId}/tokens`,
    payload
  )
  return response.data
}

export async function unbindBusinessProjectToken(
  projectId: number,
  tokenId: number,
  reason: string
) {
  const response = await api.delete<ApiResponse<unknown>>(
    `/api/business/projects/${projectId}/tokens/${tokenId}`,
    { data: { reason } }
  )
  return response.data
}

export async function deleteBusinessProject(projectId: number, reason: string) {
  const response = await api.delete<ApiResponse<unknown>>(
    `/api/business/projects/${projectId}`,
    { data: { reason } }
  )
  return response.data
}

export async function deleteBusinessCompany(companyId: number, reason: string) {
  const response = await api.delete<ApiResponse<unknown>>(
    `/api/business/companies/${companyId}`,
    { data: { reason } }
  )
  return response.data
}

/** Projects the caller owns; used to scope a self-service key creation. */
export async function getMyBusinessProjects() {
  const response = await api.get<ApiResponse<BusinessProject[]>>(
    '/api/business/self/projects'
  )
  return response.data.data
}

export type BusinessProjectMutation = {
  name: string
  budget_quota?: number
  low_balance_quota?: number
  model_limits?: string
  channel_limits?: string
  status?: number
  rate_limit_rpm?: number
  rate_limit_tpm?: number
  max_concurrent_requests?: number
  reason?: string
}

export async function getBusinessAnnouncements(): Promise<
  BusinessAnnouncement[]
> {
  const response = await api.get<ApiResponse<BusinessAnnouncement[]>>(
    '/api/business/operations/announcements'
  )
  return responseData(response.data)
}
