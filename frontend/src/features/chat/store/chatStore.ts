import { create } from 'zustand'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import {
  createConversation,
  deleteConversation,
  getConversation,
  listConversations,
  streamChatMessage,
} from '../api/chatApi'
import { getUsageSummary, type UsageSummary } from '../api/usageApi'
import type {
  ChatAudioAttachment,
  ChatConversation,
  ChatConversationSummary,
  ChatMessage,
  ChatReference,
} from '../model/chat'

const maxConversations = 30

function createMessage(
  role: ChatMessage['role'],
  content: string,
  attachments?: string[],
  references?: ChatReference[],
  uploadedFiles?: File[],
  audio?: ChatAudioAttachment,
): ChatMessage {
  return {
    id: crypto.randomUUID(),
    role,
    content,
    createdAt: new Date().toISOString(),
    attachments,
    audio,
    uploadedFiles,
    references,
  }
}

function titleFromMessage(message: string): string {
  const title = message.replace(/\s+/g, ' ').trim()
  const characters = Array.from(title)
  return characters.length > 42 ? `${characters.slice(0, 42).join('')}…` : title
}

function summaryFromConversation(conversation: ChatConversation): ChatConversationSummary {
  return {
    id: conversation.id,
    title: conversation.title,
    createdAt: conversation.createdAt,
    updatedAt: conversation.updatedAt,
  }
}

function recentFirst(conversations: ChatConversationSummary[]): ChatConversationSummary[] {
  return conversations.sort(
    (left, right) => Date.parse(right.updatedAt) - Date.parse(left.updatedAt),
  )
}

interface ChatState {
  conversations: ChatConversationSummary[]
  activeConversation: ChatConversation | null
  streamingConversationId: string | null
  streamingMessage: ChatMessage | null
  isInitialized: boolean
  isLoading: boolean
  isSending: boolean
  statusMessage: string | null
  error: string | null
  usageSummary: UsageSummary | null
  initialize: () => Promise<void>
  startConversation: () => Promise<void>
  selectConversation: (conversationId: string) => Promise<void>
  deleteConversation: (conversationId: string) => Promise<void>
  sendMessage: (
    message: string,
    documents: File[],
    options?: {
      onChunk?: (text: string) => void
      onComplete?: (reply: string) => void
      recording?: ChatAudioAttachment & { file: File }
    },
  ) => Promise<void>
  startVoiceTurn: (conversationId: string, transcript: string) => void
  appendVoiceResponseChunk: (conversationId: string, text: string) => void
  finishVoiceTurn: (conversationId: string, incomplete?: boolean, references?: ChatReference[]) => void
  reset: () => void
  dismissError: () => void
}

export const useChatStore = create<ChatState>()((set, get) => {
  let initialization: Promise<void> | null = null

  async function refreshUsage() {
    const usageSummary = await getUsageSummary()
    set({ usageSummary })
  }

  return {
    conversations: [],
    activeConversation: null,
    streamingConversationId: null,
    streamingMessage: null,
    isInitialized: false,
    isLoading: false,
    isSending: false,
    statusMessage: null,
    error: null,
    usageSummary: null,
    initialize: async () => {
      if (get().isInitialized) {
        return
      }
      if (initialization) {
        return initialization
      }

      initialization = (async () => {
        set({ isLoading: true, error: null })
        try {
          const [listedConversations, usageSummary] = await Promise.all([
            listConversations(),
            getUsageSummary(),
          ])
          let conversations = listedConversations
          let activeConversation: ChatConversation
          if (conversations.length === 0) {
            activeConversation = await createConversation()
            conversations = [summaryFromConversation(activeConversation)]
          } else {
            activeConversation = await getConversation(conversations[0].id)
          }
          set({
            conversations: recentFirst(conversations),
            activeConversation,
            usageSummary,
            isInitialized: true,
          })
        } catch (error) {
          set({ error: getErrorMessage(error) })
        } finally {
          set({ isLoading: false })
          initialization = null
        }
      })()
      return initialization
    },
    startConversation: async () => {
      const state = get()
      if (state.isLoading || state.isSending) {
        return
      }
      if (state.activeConversation && state.activeConversation.messages.length === 0) {
        return
      }

      set({ isLoading: true, error: null })
      try {
        const conversation = await createConversation()
        set((current) => ({
          conversations: recentFirst([
            summaryFromConversation(conversation),
            ...current.conversations,
          ]).slice(0, maxConversations),
          activeConversation: conversation,
        }))
      } catch (error) {
        set({ error: getErrorMessage(error) })
      } finally {
        set({ isLoading: false })
      }
    },
    selectConversation: async (conversationId) => {
      const state = get()
      if (
        state.isLoading ||
        state.isSending ||
        state.activeConversation?.id === conversationId ||
        !state.conversations.some((conversation) => conversation.id === conversationId)
      ) {
        return
      }

      set({ isLoading: true, error: null })
      try {
        const conversation = await getConversation(conversationId)
        set({ activeConversation: conversation })
      } catch (error) {
        set({ error: getErrorMessage(error) })
      } finally {
        set({ isLoading: false })
      }
    },
    deleteConversation: async (conversationId) => {
      const state = get()
      if (
        state.isLoading ||
        state.isSending ||
        !state.conversations.some((conversation) => conversation.id === conversationId)
      ) {
        return
      }

      set({ isLoading: true, error: null })
      try {
        await deleteConversation(conversationId)
        const remaining = get().conversations.filter((conversation) => conversation.id !== conversationId)
        if (get().activeConversation?.id !== conversationId) {
          set({ conversations: remaining })
          return
        }

        if (remaining.length === 0) {
          const conversation = await createConversation()
          set({
            conversations: [summaryFromConversation(conversation)],
            activeConversation: conversation,
          })
          return
        }

        const conversation = await getConversation(remaining[0].id)
        set({ conversations: remaining, activeConversation: conversation })
      } catch (error) {
        set({ error: getErrorMessage(error) })
      } finally {
        set({ isLoading: false })
      }
    },
    sendMessage: async (message, documents, options) => {
      const trimmedMessage = message.trim()
      const state = get()
      const conversation = state.activeConversation
      if (!trimmedMessage || state.isLoading || state.isSending || !conversation) {
        return
      }

      const userMessage = createMessage(
        'user',
        trimmedMessage,
        documents.map((document) => document.name),
        undefined,
        documents,
        options?.recording
          ? {
              name: options.recording.name,
              url: options.recording.url,
              durationSeconds: options.recording.durationSeconds,
            }
          : undefined,
      )
      const assistantMessage = createMessage('assistant', '')
      const updatedConversation: ChatConversation = {
        ...conversation,
        title: conversation.messages.length === 0 ? titleFromMessage(trimmedMessage) : conversation.title,
        updatedAt: userMessage.createdAt ?? new Date().toISOString(),
        messages: [...conversation.messages, userMessage],
      }
      const updatedSummaries = recentFirst([
        summaryFromConversation(updatedConversation),
        ...state.conversations.filter((item) => item.id !== conversation.id),
      ])

      set({
        conversations: updatedSummaries,
        activeConversation: updatedConversation,
        streamingConversationId: conversation.id,
        streamingMessage: assistantMessage,
        isSending: true,
        statusMessage: documents.length > 0 ? 'Reading your documents...' : 'Thinking...',
        error: null,
      })

      try {
        const response = await streamChatMessage(conversation.id, trimmedMessage, documents, {
          onChunk: (chunk) => {
            options?.onChunk?.(chunk)
            set((current) => {
              if (
                current.streamingConversationId !== conversation.id ||
                current.activeConversation?.id !== conversation.id ||
                current.streamingMessage?.id !== assistantMessage.id
              ) {
                return current
              }
              return {
                statusMessage: null,
                streamingMessage: {
                  ...current.streamingMessage,
                  content: current.streamingMessage.content + chunk,
                },
              }
            })
          },
          onStatus: (statusMessage) => set({ statusMessage }),
        })

        const completedMessage: ChatMessage = {
          ...assistantMessage,
          content: response.reply,
          references: response.references,
          documents: response.documents,
        }
        options?.onComplete?.(response.reply)
        set((current) => {
          const active = current.activeConversation
          if (!active || active.id !== conversation.id) {
            return { streamingMessage: null, error: null }
          }
          const updated: ChatConversation = {
            ...active,
            updatedAt: completedMessage.createdAt ?? new Date().toISOString(),
            messages: [...active.messages, completedMessage],
          }
          return {
            conversations: recentFirst([
              summaryFromConversation(updated),
              ...current.conversations.filter((item) => item.id !== updated.id),
            ]),
            activeConversation: updated,
            streamingMessage: null,
            error: null,
          }
        })
      } catch (error) {
        set((current) => {
          if (error instanceof ApiError && error.status === 402) {
            const active = current.activeConversation
            if (active?.id === conversation.id) {
              const prior = summaryFromConversation(conversation)
              return {
                conversations: recentFirst([
                  prior,
                  ...current.conversations.filter((item) => item.id !== conversation.id),
                ]),
                activeConversation: conversation,
                streamingMessage: null,
                error: getErrorMessage(error),
              }
            }
          }
          const partialMessage = current.streamingMessage
          const active = current.activeConversation
          if (
            !partialMessage ||
            partialMessage.content.trim() === '' ||
            !active ||
            active.id !== conversation.id
          ) {
            return { streamingMessage: null, error: getErrorMessage(error) }
          }
          const incompleteMessage = { ...partialMessage, incomplete: true }
          const updated: ChatConversation = {
            ...active,
            updatedAt: incompleteMessage.createdAt ?? new Date().toISOString(),
            messages: [...active.messages, incompleteMessage],
          }
          return {
            conversations: recentFirst([
              summaryFromConversation(updated),
              ...current.conversations.filter((item) => item.id !== updated.id),
            ]),
            activeConversation: updated,
            streamingMessage: null,
            error: getErrorMessage(error),
          }
        })
      } finally {
        try {
          await refreshUsage()
        } catch (usageError) {
          if (!get().error) {
            set({ error: getErrorMessage(usageError) })
          }
        }
        set({
          isSending: false,
          statusMessage: null,
          streamingConversationId: null,
        })
      }
    },
    startVoiceTurn: (conversationId, transcript) => {
      const state = get()
      const active = state.activeConversation
      const text = transcript.trim()
      if (!active || active.id !== conversationId || !text || state.isSending || state.isLoading) {
        return
      }

      const userMessage = createMessage('user', text)
      const assistantMessage = createMessage('assistant', '')
      const updated: ChatConversation = {
        ...active,
        title: active.messages.length === 0 ? titleFromMessage(text) : active.title,
        updatedAt: userMessage.createdAt ?? new Date().toISOString(),
        messages: [...active.messages, userMessage],
      }
      set({
        conversations: recentFirst([
          summaryFromConversation(updated),
          ...state.conversations.filter((item) => item.id !== updated.id),
        ]),
        activeConversation: updated,
        streamingConversationId: conversationId,
        streamingMessage: assistantMessage,
        isSending: true,
        statusMessage: 'Generating your response...',
        error: null,
      })
    },
    appendVoiceResponseChunk: (conversationId, text) => {
      set((state) => {
        if (
          state.streamingConversationId !== conversationId ||
          state.activeConversation?.id !== conversationId ||
          !state.streamingMessage
        ) {
          return state
        }
        return {
          statusMessage: null,
          streamingMessage: {
            ...state.streamingMessage,
            content: state.streamingMessage.content + text,
          },
        }
      })
    },
    finishVoiceTurn: (conversationId, incomplete = false, references) => {
      set((state) => {
        const active = state.activeConversation
        const streaming = state.streamingMessage
        if (
          state.streamingConversationId !== conversationId ||
          !active ||
          active.id !== conversationId ||
          !streaming
        ) {
          return state
        }

        const messages = streaming.content.trim()
          ? [...active.messages, { ...streaming, incomplete, references }]
          : active.messages
        const updated: ChatConversation = {
          ...active,
          updatedAt: new Date().toISOString(),
          messages,
        }
        return {
          conversations: recentFirst([
            summaryFromConversation(updated),
            ...state.conversations.filter((item) => item.id !== updated.id),
          ]),
          activeConversation: updated,
          streamingMessage: null,
          streamingConversationId: null,
          isSending: false,
          statusMessage: null,
        }
      })
    },
    reset: () =>
      set({
        conversations: [],
        activeConversation: null,
        streamingConversationId: null,
        streamingMessage: null,
        isInitialized: false,
        isLoading: false,
        isSending: false,
        statusMessage: null,
        error: null,
        usageSummary: null,
      }),
    dismissError: () => set({ error: null }),
  }
})
