export type ExecutionLanguage = 'python' | 'javascript' | 'go'

export type ExecutionStatus = 'completed' | 'failed' | 'timeout'

export interface CodeExecutionRequest {
  language: ExecutionLanguage
  source: string
}

export interface CodeExecutionResult {
  executionId: string
  language: ExecutionLanguage
  status: ExecutionStatus
  exitCode: number | null
  stdout: string
  stderr: string
  durationMillis: number
  memoryUsageBytes: number | null
  stdoutTruncated: boolean
  stderrTruncated: boolean
}
