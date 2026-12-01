export class ApiError extends Error {
  readonly status?: number

  constructor(message: string, status?: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export function getErrorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) {
    return 'Something went wrong. Please try again.'
  }

  if (error.status === 413) {
    return 'The message or document upload is too large. Reduce the size and try again.'
  }

  if (error.status === 502 || error.status === 503) {
    return 'The AI service is temporarily unavailable. Please try again.'
  }

  return error.message
}
