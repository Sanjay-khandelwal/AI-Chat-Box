import { postJson } from '../../../shared/api/apiClient'
import type {
  CodeExecutionRequest,
  CodeExecutionResult,
  ExecutionStatus,
} from '../model/execution'

function isExecutionResult(value: unknown): value is CodeExecutionResult {
  if (typeof value !== 'object' || value === null) {
    return false
  }
  const result = value as Record<string, unknown>
  const validStatuses: ExecutionStatus[] = ['completed', 'failed', 'timeout']
  return (
    typeof result.executionId === 'string' &&
    (result.language === 'python' || result.language === 'javascript' || result.language === 'go') &&
    typeof result.status === 'string' &&
    validStatuses.includes(result.status as ExecutionStatus) &&
    (typeof result.exitCode === 'number' || result.exitCode === null) &&
    typeof result.stdout === 'string' &&
    typeof result.stderr === 'string' &&
    typeof result.durationMillis === 'number' &&
    (typeof result.memoryUsageBytes === 'number' || result.memoryUsageBytes === null) &&
    typeof result.stdoutTruncated === 'boolean' &&
    typeof result.stderrTruncated === 'boolean'
  )
}

export function executeCode(request: CodeExecutionRequest): Promise<CodeExecutionResult> {
  return postJson('/executions', request, isExecutionResult)
}
