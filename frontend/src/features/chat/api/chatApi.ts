import {
  deleteResource,
  getJson,
  postEventStream,
  postJson,
  type ServerSentEvent,
} from '../../../shared/api/apiClient'
import { ApiError } from '../../../shared/api/ApiError'
import type {
  ChatConversation,
  ChatConversationSummary,
  ChatConversationsResponse,
  ChatDocument,
  ChatReference,
  ChatResponse,
} from '../model/chat'

export interface ChatStreamHandlers {
  onChunk: (text: string) => void
  onStatus: (message: string) => void
}

function isChatReference(value: unknown): value is ChatReference {
  return (
    isRecord(value) &&
    typeof value.id === 'string' &&
    typeof value.name === 'string' &&
    typeof value.location === 'string'
  )
}

function isChatDocument(value: unknown): value is ChatDocument {
  return (
    isRecord(value) &&
    typeof value.id === 'string' &&
    typeof value.name === 'string' &&
    typeof value.format === 'string' &&
    typeof value.url === 'string'
  )
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isConversationSummary(value: unknown): value is ChatConversationSummary {
  return (
    isRecord(value) &&
    typeof value.id === 'string' &&
    typeof value.title === 'string' &&
    typeof value.createdAt === 'string' &&
    typeof value.updatedAt === 'string'
  )
}

function isConversationList(value: unknown): value is ChatConversationsResponse {
  return (
    isRecord(value) &&
    Array.isArray(value.conversations) &&
    value.conversations.every(isConversationSummary)
  )
}

function isConversation(value: unknown): value is ChatConversation {
  return (
    isConversationSummary(value) &&
    isRecord(value) &&
    Array.isArray(value.messages) &&
    value.messages.every((message) =>
      isRecord(message) &&
      typeof message.id === 'string' &&
      (message.role === 'user' || message.role === 'assistant') &&
      typeof message.content === 'string' &&
      typeof message.createdAt === 'string' &&
      (message.attachments === undefined ||
        (Array.isArray(message.attachments) && message.attachments.every((item) => typeof item === 'string'))) &&
      (message.references === undefined ||
        (Array.isArray(message.references) && message.references.every(isChatReference))) &&
      (message.documents === undefined ||
        (Array.isArray(message.documents) && message.documents.every(isChatDocument))) &&
      (message.incomplete === undefined || typeof message.incomplete === 'boolean'),
    )
  )
}

function decodeEvent(event: ServerSentEvent): Record<string, unknown> {
  let payload: unknown
  try {
    payload = JSON.parse(event.data)
  } catch {
    throw new ApiError('The server returned an invalid streaming response.')
  }
  if (!isRecord(payload)) {
    throw new ApiError('The server returned an invalid streaming response.')
  }
  return payload
}

export async function listConversations(): Promise<ChatConversationSummary[]> {
  const response = await getJson('/conversations', isConversationList)
  return response.conversations
}

export function createConversation(): Promise<ChatConversation> {
  return postJson('/conversations', {}, isConversation)
}

export function getConversation(conversationId: string): Promise<ChatConversation> {
  return getJson(`/conversations/${encodeURIComponent(conversationId)}`, isConversation)
}

export function deleteConversation(conversationId: string): Promise<void> {
  return deleteResource(`/conversations/${encodeURIComponent(conversationId)}`)
}

export async function streamChatMessage(
  conversationId: string,
  message: string,
  documents: File[],
  handlers: ChatStreamHandlers,
): Promise<ChatResponse> {
  const request = new FormData()
  request.set('message', message)
  documents.forEach((document) => request.append('documents', document))

  let reply = ''
  let references: ChatReference[] = []
  let generatedDocuments: ChatDocument[] = []
  let completed = false
  await postEventStream(
    `/conversations/${encodeURIComponent(conversationId)}/messages/stream`,
    request,
    (event) => {
      const payload = decodeEvent(event)
      switch (event.event) {
        case 'status':
          if (typeof payload.message !== 'string') {
            throw new ApiError('The server returned an invalid streaming response.')
          }
          handlers.onStatus(payload.message)
          break
        case 'chunk':
          if (typeof payload.text !== 'string') {
            throw new ApiError('The server returned an invalid streaming response.')
          }
          reply += payload.text
          handlers.onChunk(payload.text)
          break
        case 'complete':
          if (!Array.isArray(payload.references) || !payload.references.every(isChatReference)) {
            throw new ApiError('The server returned invalid source references.')
          }
          if (payload.documents !== undefined &&
              (!Array.isArray(payload.documents) || !payload.documents.every(isChatDocument))) {
            throw new ApiError('The server returned invalid generated documents.')
          }
          references = payload.references
          generatedDocuments = Array.isArray(payload.documents) ? payload.documents : []
          completed = true
          break
        case 'error':
          throw new ApiError(
            typeof payload.error === 'string' ? payload.error : 'The AI service request failed.',
            typeof payload.status === 'number' ? payload.status : 502,
          )
        default:
          throw new ApiError('The server returned an unknown streaming event.')
      }
    },
  )

  if (!completed) {
    throw new ApiError('The server stream ended before the response was complete.')
  }
  return { reply, references, documents: generatedDocuments }
}
