import { getJson } from '../../../shared/api/apiClient'

export interface UsageEntry {
  inputTokens: number
  outputTokens: number
  credits: number
  model: string
  createdAt: string
}

export interface UsageSummary {
  periodStart: string
  allowance: number
  used: number
  reserved: number
  remaining: number
  inputTokens: number
  outputTokens: number
  entries: UsageEntry[]
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isUsageEntry(value: unknown): value is UsageEntry {
  return (
    isRecord(value) &&
    typeof value.inputTokens === 'number' &&
    typeof value.outputTokens === 'number' &&
    typeof value.credits === 'number' &&
    typeof value.model === 'string' &&
    typeof value.createdAt === 'string'
  )
}

function isUsageSummary(value: unknown): value is UsageSummary {
  return (
    isRecord(value) &&
    typeof value.periodStart === 'string' &&
    typeof value.allowance === 'number' &&
    typeof value.used === 'number' &&
    typeof value.reserved === 'number' &&
    typeof value.remaining === 'number' &&
    typeof value.inputTokens === 'number' &&
    typeof value.outputTokens === 'number' &&
    Array.isArray(value.entries) &&
    value.entries.every(isUsageEntry)
  )
}

export function getUsageSummary(): Promise<UsageSummary> {
  return getJson('/usage', isUsageSummary)
}
