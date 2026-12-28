import { ApiError } from './ApiError'

const apiBaseUrl = (import.meta.env.VITE_API_BASE_URL || '/api').replace(/\/$/, '')
const maxStreamEventCharacters = 1 << 20

export interface ServerSentEvent {
  event: string
  data: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function getServerError(payload: unknown): string | undefined {
  if (isRecord(payload) && typeof payload.error === 'string') {
    return payload.error
  }

  return undefined
}

export async function getJson<TResponse>(
  path: string,
  isResponse: (value: unknown) => value is TResponse,
): Promise<TResponse> {
  return requestJson(path, { method: 'GET' }, isResponse)
}

export async function postJson<TResponse>(
  path: string,
  body: unknown,
  isResponse: (value: unknown) => value is TResponse,
): Promise<TResponse> {
  return requestJson(
    path,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
    isResponse,
  )
}

export async function postBlob(path: string, body: unknown, contentType: string): Promise<Blob> {
  const response = await sendRequest(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!response.ok) {
    const payload = await readErrorPayload(response)
    throw new ApiError(
      getServerError(payload) ?? `Request failed with status ${response.status}.`,
      response.status,
    )
  }
  if (response.headers.get('content-type')?.split(';', 1)[0].trim() !== contentType) {
    throw new ApiError('The server returned an invalid audio response.', response.status)
  }
  return response.blob()
}

export async function putJson<TResponse>(
  path: string,
  body: unknown,
  isResponse: (value: unknown) => value is TResponse,
): Promise<TResponse> {
  return requestJson(
    path,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
    isResponse,
  )
}

export async function postFormData<TResponse>(
  path: string,
  body: FormData,
  isResponse: (value: unknown) => value is TResponse,
): Promise<TResponse> {
  return requestJson(path, { method: 'POST', body }, isResponse)
}

export async function deleteResource(path: string): Promise<void> {
  const response = await sendRequest(path, { method: 'DELETE' })
  if (!response.ok) {
    const payload = await readErrorPayload(response)
    throw new ApiError(
      getServerError(payload) ?? `Request failed with status ${response.status}.`,
      response.status,
    )
  }
}

export async function postResource(path: string): Promise<void> {
  const response = await sendRequest(path, { method: 'POST' })
  if (!response.ok) {
    const payload = await readErrorPayload(response)
    throw new ApiError(
      getServerError(payload) ?? `Request failed with status ${response.status}.`,
      response.status,
    )
  }
}

export async function postEventStream(
  path: string,
  body: FormData,
  onEvent: (event: ServerSentEvent) => void,
): Promise<void> {
  const controller = new AbortController()
  const response = await sendRequest(path, {
    method: 'POST',
    headers: { Accept: 'text/event-stream' },
    body,
    signal: controller.signal,
  })

  if (!response.ok) {
    const payload = await readErrorPayload(response)
    throw new ApiError(
      getServerError(payload) ?? `Request failed with status ${response.status}.`,
      response.status,
    )
  }
  if (!response.headers.get('content-type')?.includes('text/event-stream') || !response.body) {
    throw new ApiError('The server returned an invalid response.', response.status)
  }

  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  let eventName = 'message'
  let dataLines: string[] = []
  let eventCharacters = 0

  function dispatchEvent() {
    if (dataLines.length > 0) {
      onEvent({ event: eventName, data: dataLines.join('\n') })
    }
    eventName = 'message'
    dataLines = []
    eventCharacters = 0
  }

  function processLine(line: string) {
    if (line === '') {
      dispatchEvent()
      return
    }
    if (line.startsWith(':')) {
      return
    }

    const separator = line.indexOf(':')
    const field = separator < 0 ? line : line.slice(0, separator)
    let value = separator < 0 ? '' : line.slice(separator + 1)
    if (value.startsWith(' ')) {
      value = value.slice(1)
    }

    if (field === 'event') {
      eventName = value
    } else if (field === 'data') {
      eventCharacters += value.length
      if (eventCharacters > maxStreamEventCharacters) {
        throw new ApiError('The server stream event is too large.', response.status)
      }
      dataLines.push(value)
    }
  }

  try {
    while (true) {
      const { value, done } = await reader.read()
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true })

      let newline = buffer.indexOf('\n')
      while (newline >= 0) {
        processLine(buffer.slice(0, newline).replace(/\r$/, ''))
        buffer = buffer.slice(newline + 1)
        newline = buffer.indexOf('\n')
      }
      if (buffer.length > maxStreamEventCharacters) {
        throw new ApiError('The server stream event is too large.', response.status)
      }
      if (done) {
        if (buffer.length > 0) {
          processLine(buffer.replace(/\r$/, ''))
        }
        dispatchEvent()
        return
      }
    }
  } catch (error) {
    controller.abort()
    throw error
  } finally {
    reader.releaseLock()
  }
}

async function requestJson<TResponse>(
  path: string,
  init: RequestInit,
  isResponse: (value: unknown) => value is TResponse,
): Promise<TResponse> {
  const response = await sendRequest(path, init)
  if (!response.ok) {
    const payload = await readErrorPayload(response)
    throw new ApiError(
      getServerError(payload) ?? `Request failed with status ${response.status}.`,
      response.status,
    )
  }

  const payload = await readResponsePayload(response)
  if (!isResponse(payload)) {
    throw new ApiError('The server returned an unexpected response.', response.status)
  }

  return payload
}

async function sendRequest(path: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(`${apiBaseUrl}${path}`, { ...init, credentials: 'include' })
  } catch {
    throw new ApiError('Unable to connect to the server. Check your connection and try again.')
  }
}

async function readResponsePayload(response: Response): Promise<unknown> {
  try {
    return await response.json()
  } catch {
    throw new ApiError('The server returned an invalid response.', response.status)
  }
}

async function readErrorPayload(response: Response): Promise<unknown> {
  try {
    return await response.json()
  } catch {
    return undefined
  }
}
