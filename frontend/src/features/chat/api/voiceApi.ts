import { getJson, postBlob } from '../../../shared/api/apiClient'

const apiBaseUrl = (import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '')

export interface VoiceOption {
  id: string
  name: string
  style: string
  avatar: string
}

export interface VoiceOptionsResponse {
  voices: VoiceOption[]
  default_voice: string
}

function isVoiceOptionsResponse(value: unknown): value is VoiceOptionsResponse {
  return (
    isRecord(value) &&
    Array.isArray(value.voices) &&
    value.voices.every(
      (voice) =>
        isRecord(voice) &&
        typeof voice.id === 'string' &&
        typeof voice.name === 'string' &&
        typeof voice.style === 'string' &&
        typeof voice.avatar === 'string',
    ) &&
    typeof value.default_voice === 'string'
  )
}

export interface VoiceServerMessage {
  type: string
  conversation_id?: string
  transcript?: string
  text?: string
  status?: string
  error?: string
  mime_type?: string
  data?: string
  audio_sample_rate?: number
  max_audio_size?: number
  references?: Array<{ id: string; name: string; location: string }>
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function parseVoiceMessage(data: string): VoiceServerMessage {
  const parsed: unknown = JSON.parse(data)
  if (!isRecord(parsed) || typeof parsed.type !== 'string') {
    throw new Error('The voice service returned an invalid message.')
  }
  const message: VoiceServerMessage = { type: parsed.type }
  if (typeof parsed.conversation_id === 'string') message.conversation_id = parsed.conversation_id
  if (typeof parsed.transcript === 'string') message.transcript = parsed.transcript
  if (typeof parsed.text === 'string') message.text = parsed.text
  if (typeof parsed.status === 'string') message.status = parsed.status
  if (typeof parsed.error === 'string') message.error = parsed.error
  if (typeof parsed.mime_type === 'string') message.mime_type = parsed.mime_type
  if (typeof parsed.data === 'string') message.data = parsed.data
  if (typeof parsed.audio_sample_rate === 'number') message.audio_sample_rate = parsed.audio_sample_rate
  if (typeof parsed.max_audio_size === 'number') message.max_audio_size = parsed.max_audio_size
  if (
    Array.isArray(parsed.references) &&
    parsed.references.every(
      (reference) =>
        isRecord(reference) &&
        typeof reference.id === 'string' &&
        typeof reference.name === 'string' &&
        typeof reference.location === 'string',
    )
  ) {
    message.references = parsed.references.map((reference) => ({
      id: String(reference.id),
      name: String(reference.name),
      location: String(reference.location),
    }))
  }
  return message
}

export function getVoiceOptions(): Promise<VoiceOptionsResponse> {
  return getJson('/voice/options', isVoiceOptionsResponse)
}

export function previewVoice(voice: string): Promise<Blob> {
  return postBlob('/voice/preview', { voice }, 'audio/wav')
}

export function synthesizeVoiceText(text: string, voice: string): Promise<Blob> {
  return postBlob('/voice/synthesize', { text, voice }, 'audio/wav')
}

export function connectVoiceSocket(
  conversationId: string,
  voice: string,
  onMessage: (message: VoiceServerMessage) => void,
  onClose: () => void,
): Promise<WebSocket> {
  const endpoint = new URL(`${apiBaseUrl}/voice/ws`, window.location.href)
  endpoint.protocol = endpoint.protocol === 'https:' ? 'wss:' : 'ws:'
  const socket = new WebSocket(endpoint)
  let connected = false
  let resolved = false

  return new Promise((resolve, reject) => {
    const timeout = window.setTimeout(() => {
      socket.close()
      reject(new Error('The voice session did not start in time.'))
    }, 15_000)

    socket.addEventListener('open', () => {
        socket.send(JSON.stringify({ type: 'session_started', conversation_id: conversationId, voice }))
    })
    socket.addEventListener('message', (event) => {
      if (typeof event.data !== 'string') {
        socket.close(1003, 'Expected a JSON message')
        return
      }
      let message: VoiceServerMessage
      try {
        message = parseVoiceMessage(event.data)
      } catch {
        socket.close(1003, 'Invalid voice message')
        if (!resolved) {
          window.clearTimeout(timeout)
          reject(new Error('The voice service returned an invalid message.'))
        }
        return
      }
      onMessage(message)
      if (!resolved && message.type === 'session_started') {
        resolved = true
        connected = true
        window.clearTimeout(timeout)
        resolve(socket)
      }
    })
    socket.addEventListener('error', () => {
      if (!resolved) {
        window.clearTimeout(timeout)
        reject(new Error('Unable to connect to the voice service.'))
      }
    })
    socket.addEventListener('close', () => {
      window.clearTimeout(timeout)
      if (!resolved) {
        reject(new Error('The voice session closed before it started.'))
      } else if (connected) {
        connected = false
        onClose()
      }
    })
  })
}

export function sendVoiceControl(socket: WebSocket, type: 'interrupt' | 'session_ended'): void {
  if (socket.readyState === WebSocket.OPEN) {
    socket.send(JSON.stringify({ type }))
  }
}

export function sendVoiceAudio(socket: WebSocket, audio: Blob): void {
  if (socket.readyState !== WebSocket.OPEN) {
    throw new Error('The voice connection is not ready.')
  }
  socket.send(JSON.stringify({ type: 'audio_chunk', filename: 'speech.wav' }))
  socket.send(audio)
}
