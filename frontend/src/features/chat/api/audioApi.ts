import { postFormData } from '../../../shared/api/apiClient'
import { ApiError } from '../../../shared/api/ApiError'

const maxAudioBytes = 25 * 1024 * 1024

interface TranscriptionResponse {
  text: string
}

function isTranscriptionResponse(value: unknown): value is TranscriptionResponse {
  return (
    typeof value === 'object' &&
    value !== null &&
    'text' in value &&
    typeof value.text === 'string'
  )
}

export async function transcribeAudio(file: File): Promise<string> {
  if (file.size > maxAudioBytes) {
    throw new ApiError('Audio recordings must be 25 MB or smaller.', 413)
  }
  const form = new FormData()
  form.set('file', file)
  const response = await postFormData(
    '/audio/transcriptions',
    form,
    isTranscriptionResponse,
  )
  return response.text
}
