import { useEffect, useRef } from 'react'
import type { ChatMessage } from '../model/chat'
import { AssistantMessage } from './AssistantMessage'
import { RobotAvatarIcon } from './RobotAvatarIcon'
import { UserMessage } from './UserMessage'

interface ChatTranscriptProps {
  messages: ChatMessage[]
  isSending: boolean
  statusMessage: string | null
}

export function ChatTranscript({ messages, isSending, statusMessage }: ChatTranscriptProps) {
  const bottomRef = useRef<HTMLDivElement>(null)
  const isInitialScroll = useRef(true)
  const uploadedFiles = messages.flatMap((message) => message.uploadedFiles ?? [])

  useEffect(() => {
    const bottom = bottomRef.current
    const transcript = bottom?.parentElement
    if (!bottom || !transcript) {
      return
    }

    const scrollsPage = getComputedStyle(transcript).overflowY === 'visible'
    if (isInitialScroll.current) {
      isInitialScroll.current = false
      if (scrollsPage) {
        bottom.scrollIntoView({ behavior: 'auto', block: 'end' })
      } else {
        transcript.scrollTop = transcript.scrollHeight
      }
      return
    }

    const distanceFromBottom = scrollsPage
      ? document.documentElement.scrollHeight - window.scrollY - window.innerHeight
      : transcript.scrollHeight - transcript.scrollTop - transcript.clientHeight
    if (distanceFromBottom < 120) {
      const behavior = window.matchMedia('(prefers-reduced-motion: reduce)').matches
        ? 'auto'
        : 'smooth'
      if (scrollsPage) {
        bottom.scrollIntoView({ behavior, block: 'end' })
      } else {
        transcript.scrollTo({ top: transcript.scrollHeight, behavior })
      }
    }
  }, [messages, isSending])

  if (messages.length === 0 && !isSending) {
    return (
      <section className="transcript empty-state" aria-label="Conversation">
        <div className="empty-icon" role="img" aria-label="AI assistant">
          <RobotAvatarIcon />
        </div>
        <h2>What can I help with?</h2>
        <p>Ask a question, explore an idea, or get help with something you are working on.</p>
      </section>
    )
  }

  const lastMessage = messages[messages.length - 1]
  const isWaitingForFirstChunk =
    lastMessage?.role === 'assistant' && lastMessage.content === ''

  return (
    <section className="transcript" aria-label="Conversation" aria-live="polite">
      {messages.map((message) => {
        if (message.role === 'assistant' && message.content === '') {
          return null
        }
        if (message.role === 'assistant') {
          return (
            <AssistantMessage
              key={message.id}
              content={message.content}
              references={message.references}
              uploadedFiles={uploadedFiles}
            />
          )
        }
        return (
          <UserMessage
            key={message.id}
            content={message.content}
            attachments={message.attachments}
            uploadedFiles={message.uploadedFiles}
          />
        )
      })}
      {isSending && isWaitingForFirstChunk && (
        <p className="typing-indicator">{statusMessage || 'Assistant is thinking…'}</p>
      )}
      <div ref={bottomRef} />
    </section>
  )
}
