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

export const VOUCHER_PERMISSION_RESOURCE = 'business_voucher'

export const VOUCHER_PERMISSION_ACTIONS = {
  READ: 'read',
  CREATE: 'create',
  APPROVE: 'approve',
  REVOKE: 'revoke',
} as const

export const VOUCHER_GRANT_QUERY_KEY = ['finance', 'voucher-grants'] as const
export const VOUCHER_QUERY_KEY = ['finance', 'vouchers'] as const
export const VOUCHER_SELF_QUERY_KEY = ['business', 'self', 'vouchers'] as const
export const VOUCHER_SUMMARY_QUERY_KEY = [
  'business',
  'self',
  'vouchers',
  'summary',
] as const
export const STATEMENT_QUERY_KEY = ['finance', 'statements'] as const

export type VoucherGrantStatus = 'pending' | 'approved' | 'rejected'
export type UserVoucherStatus = 'active' | 'exhausted' | 'expired' | 'revoked'

export type VoucherGrant = {
  id: number
  company_id: number
  beneficiary_user_id: number
  input_amount: string
  currency: string
  amount_quota: number
  external_reference: string
  reason: string
  note: string
  expires_at: number
  status: VoucherGrantStatus
  created_by: number
  approved_by: number
  rejected_by: number
  rejection_reason: string
  created_at: number
  updated_at: number
}

export type UserVoucher = {
  id: number
  grant_id: number
  user_id: number
  company_id: number
  amount_quota: number
  remaining_quota: number
  used_quota: number
  expires_at: number
  status: UserVoucherStatus
  created_at: number
}

export type VoucherSummary = {
  available_quota: number
  used_quota: number
  expired_quota: number
}

export type BillingStatement = {
  id: number
  company_id: number
  period: string
  period_start: number
  period_end: number
  total_usage_quota: number
  voucher_quota: number
  paid_quota: number
  expired_voucher_quota: number
  discrepancy_quota: number
  cost_quota: number
  gross_margin_quota: number
  cost_ratio: number
  status: 'draft' | 'confirmed'
  generated_at: number
  confirmed_at: number
  confirmed_by: number
}

export type ApiEnvelope<T> = {
  success: boolean
  message?: string
  data?: T
}

export type PageEnvelope<T> = {
  items?: T[]
  records?: T[]
  total?: number
}

function unwrap<T>(envelope: ApiEnvelope<T>): T {
  if (!envelope.success || envelope.data === undefined) {
    throw new Error(envelope.message || 'Voucher request failed')
  }
  return envelope.data
}

function pageItems<T>(page: PageEnvelope<T> | T[] | undefined): T[] {
  if (!page) return []
  if (Array.isArray(page)) return page
  return page.items ?? page.records ?? []
}

export async function getVoucherGrants(params: {
  status?: string
  company_id?: number
  keyword?: string
}): Promise<VoucherGrant[]> {
  const response = await api.get<ApiEnvelope<PageEnvelope<VoucherGrant>>>(
    '/api/business/finance/voucher-grants',
    { params: { p: 1, page_size: 50, ...params } }
  )
  return pageItems(unwrap(response.data))
}

export async function createVoucherGrant(payload: {
  company_id: number
  beneficiary_user_id: number
  input_amount: string
  currency: string
  external_reference: string
  reason: string
  note?: string
  expires_at: number
}): Promise<VoucherGrant> {
  const response = await api.post<ApiEnvelope<VoucherGrant>>(
    '/api/business/finance/voucher-grants',
    payload
  )
  return unwrap(response.data)
}

export async function approveVoucherGrant(id: number): Promise<UserVoucher> {
  const response = await api.post<ApiEnvelope<UserVoucher>>(
    `/api/business/finance/voucher-grants/${id}/approve`
  )
  return unwrap(response.data)
}

export async function rejectVoucherGrant(
  id: number,
  reason: string
): Promise<VoucherGrant> {
  const response = await api.post<ApiEnvelope<VoucherGrant>>(
    `/api/business/finance/voucher-grants/${id}/reject`,
    { reason }
  )
  return unwrap(response.data)
}

export async function getUserVouchers(params: {
  status?: string
  company_id?: number
}): Promise<UserVoucher[]> {
  const response = await api.get<ApiEnvelope<PageEnvelope<UserVoucher>>>(
    '/api/business/finance/vouchers',
    { params: { p: 1, page_size: 50, ...params } }
  )
  return pageItems(unwrap(response.data))
}

export async function revokeUserVoucher(
  id: number,
  reason: string
): Promise<UserVoucher> {
  const response = await api.post<ApiEnvelope<UserVoucher>>(
    `/api/business/finance/vouchers/${id}/revoke`,
    { reason }
  )
  return unwrap(response.data)
}

export async function getMyVoucherSummary(): Promise<VoucherSummary> {
  const response = await api.get<ApiEnvelope<VoucherSummary>>(
    '/api/business/self/vouchers/summary'
  )
  return unwrap(response.data)
}

export async function getMyVouchers(): Promise<UserVoucher[]> {
  const response = await api.get<ApiEnvelope<PageEnvelope<UserVoucher>>>(
    '/api/business/self/vouchers',
    { params: { p: 1, page_size: 50 } }
  )
  return pageItems(unwrap(response.data))
}

export async function getBillingStatements(params: {
  period?: string
  company_id?: number
  status?: string
}): Promise<BillingStatement[]> {
  const response = await api.get<ApiEnvelope<PageEnvelope<BillingStatement>>>(
    '/api/business/finance/statements',
    { params: { p: 1, page_size: 50, ...params } }
  )
  return pageItems(unwrap(response.data))
}

export async function generateBillingStatement(payload: {
  company_id: number
  period: string
}): Promise<BillingStatement> {
  const response = await api.post<ApiEnvelope<BillingStatement>>(
    '/api/business/finance/statements/generate',
    payload
  )
  return unwrap(response.data)
}

export async function confirmBillingStatement(
  id: number
): Promise<BillingStatement> {
  const response = await api.post<ApiEnvelope<BillingStatement>>(
    `/api/business/finance/statements/${id}/confirm`
  )
  return unwrap(response.data)
}

export async function exportBillingStatements(params: {
  period?: string
  company_id?: number
  status?: string
}): Promise<Blob> {
  const response = await api.get<Blob>(
    '/api/business/finance/statements/export',
    { responseType: 'blob', params }
  )
  return response.data
}

export function previousStatementPeriod(): string {
  const now = new Date()
  now.setDate(1)
  now.setMonth(now.getMonth() - 1)
  const month = String(now.getMonth() + 1).padStart(2, '0')
  return `${now.getFullYear()}-${month}`
}
