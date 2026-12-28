export interface ChatResponse {
  reply: string
  references: ChatReference[]
  documents: ChatDocument[]
}

export interface ChatReference {
  id: string
  name: string
  location: string
}

export interface ChatDocument {
  id: string
  conversationId: string
  name: string
  format: string
  url: string
}

export type ChatRole = 'user' | 'assistant'

export interface ChatAudioAttachment {
  name: string
  url: string
  durationSeconds: number
}

export interface ChatConversationSummary {
  id: string
  title: string
  createdAt: string
  updatedAt: string
}

export interface ChatConversation extends ChatConversationSummary {
  messages: ChatMessage[]
}

export interface ChatConversationsResponse {
  conversations: ChatConversationSummary[]
}

export interface ChatMessage {
  id: string
  role: ChatRole
  content: string
  createdAt?: string
  attachments?: string[]
  audio?: ChatAudioAttachment
  uploadedFiles?: File[]
  references?: ChatReference[]
  documents?: ChatDocument[]
  incomplete?: boolean
}
