import { get, post, put } from '@/utils/request'

// Shapes mirror internal/types/contribution.go and
// internal/handler/custom_agent_employee.go. These routes accept a signed-in
// session only (no API key); the server scopes every call to the caller's
// workspace, and to the caller for the "mine" endpoints.

export type ContributionStatus = 'pending' | 'approved' | 'rejected' | 'withdrawn'

export interface Contribution {
  id: string
  submitter_id: string
  submitter_name: string
  title: string
  content: string
  source_session_id: string
  source_message_id: string
  status: ContributionStatus
  reviewer_id: string
  review_note: string
  target_kb_id: string
  knowledge_id: string
  reviewed_at: string | null
  created_at: string
  updated_at: string
}

export interface ContributionConfig {
  enabled: boolean
  /** Only filled in for members who can see knowledge bases. */
  target_kb_id: string
  target_kb_name: string
  pending_count?: number
  max_pending: number
  max_content_length: number
}

export interface ContributionPage {
  data: Contribution[]
  total: number
  page: number
  page_size: number
}

export interface EmployeeAgent {
  id: string
  name: string
  description: string
  avatar: string
  /** 'quick-answer' uses the plain chat endpoint, anything else the agent one. */
  agent_mode: string
}

export interface ContributionListParams {
  status?: ContributionStatus | ''
  page?: number
  page_size?: number
}

function cleanParams(params: ContributionListParams = {}) {
  const out: Record<string, string | number> = {}
  if (params.status) out.status = params.status
  if (params.page) out.page = params.page
  if (params.page_size) out.page_size = params.page_size
  return out
}

/** Agents the workspace opened to employees (name and description only). */
export async function listEmployeeAgents(): Promise<EmployeeAgent[]> {
  const res: any = await get('/api/v1/employee/agents')
  return res?.data ?? []
}

export async function getContributionConfig(): Promise<ContributionConfig> {
  const res: any = await get('/api/v1/contributions/config')
  return res.data
}

/** Administrators: choose where approved content goes. Empty switches it off. */
export async function setContributionTarget(targetKbId: string): Promise<ContributionConfig> {
  const res: any = await put('/api/v1/contributions/config', { target_kb_id: targetKbId })
  return res.data
}

export async function submitContribution(body: {
  title?: string
  content: string
  source_session_id?: string
  source_message_id?: string
}): Promise<Contribution> {
  const res: any = await post('/api/v1/contributions', body)
  return res.data
}

export async function listMyContributions(params?: ContributionListParams): Promise<ContributionPage> {
  return (await get('/api/v1/contributions/mine', { params: cleanParams(params) })) as ContributionPage
}

export async function withdrawContribution(id: string): Promise<Contribution> {
  const res: any = await post(`/api/v1/contributions/${encodeURIComponent(id)}/withdraw`, {})
  return res.data
}

export async function listContributions(params?: ContributionListParams): Promise<ContributionPage> {
  return (await get('/api/v1/contributions', { params: cleanParams(params) })) as ContributionPage
}

export async function getPendingContributionCount(): Promise<number> {
  const res: any = await get('/api/v1/contributions/pending-count')
  return Number(res?.data?.count ?? 0)
}

export async function approveContribution(
  id: string,
  edits?: { title?: string; content?: string },
): Promise<Contribution> {
  const res: any = await post(`/api/v1/contributions/${encodeURIComponent(id)}/approve`, edits ?? {})
  return res.data
}

export async function rejectContribution(id: string, note?: string): Promise<Contribution> {
  const res: any = await post(`/api/v1/contributions/${encodeURIComponent(id)}/reject`, { note: note ?? '' })
  return res.data
}