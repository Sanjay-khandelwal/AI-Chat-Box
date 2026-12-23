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
        <h2>How can I help you today?</h2>
        <p>Ask a question, explore an idea, or get help with something you are working on.</p>
      </section>
    )
  }

  const lastMessage = messages[messages.length - 1]
  const isWaitingForFirstChunk =
    lastMessage?.role === 'assistant' && lastMessage.content === ''
  const precedingMessage = messages[messages.length - 2]
  const isGeneratingImage =
    isSending &&
    isWaitingForFirstChunk &&
    precedingMessage?.role === 'user' &&
    /^\/image(?:\s|$)/i.test(precedingMessage.content.trim())
  const isGeneratingDocument =
    isSending &&
    (statusMessage?.startsWith('Generating document:') === true ||
      (isWaitingForFirstChunk &&
        precedingMessage?.role === 'user' &&
        /(pdf|docx|word document|markdown document|generate document|create document|make document)/i.test(
          precedingMessage.content.trim(),
        )))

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
              documents={message.documents}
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
            audio={message.audio}
          />
        )
      })}
      {isGeneratingImage && (
        <div className="message-row message-row-assistant" role="status" aria-live="polite">
          <div className="message-avatar message-avatar-assistant" role="img" aria-label="AI assistant">
            <span className="assistant-avatar-robot">
              <RobotAvatarIcon />
            </span>
          </div>
          <div className="message-content image-generation-content">
            <div className="image-generation-card">
              <div className="image-generation-preview" aria-hidden="true">
                <span className="image-generation-glow" />
                <span className="image-generation-shimmer" />
              </div>
              <div className="image-generation-caption">
                <span className="image-generation-spinner" aria-hidden="true" />
                <div>
                  <strong>Creating your image</strong>
                  <p>Bringing your prompt to life. This may take a moment.</p>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}
      {isGeneratingDocument && (
        <div className="message-row message-row-assistant" role="status" aria-live="polite">
          <div className="message-avatar message-avatar-assistant" role="img" aria-label="AI assistant">
            <span className="assistant-avatar-robot">
              <RobotAvatarIcon />
            </span>
          </div>
          <div className="message-content document-generation-content">
            <div className="document-generation-card">
              <div className="document-generation-preview" aria-hidden="true">
                <span className="document-page document-page-back" />
                <span className="document-page document-page-front">
                  <span />
                  <span />
                  <span />
                  <span />
                </span>
                <span className="document-generation-shimmer" />
              </div>
              <div className="document-generation-caption">
                <span className="document-generation-spinner" aria-hidden="true" />
                <div>
                  <strong>
                    {statusMessage?.startsWith('Generating document:')
                      ? statusMessage.replace('Generating document: ', '')
                      : statusMessage || 'Preparing your document'}
                  </strong>
                  <p>Formatting the content and preparing a download.</p>
                </div>
              </div>
            </div>
          </div>
        </div>
      )}
      {isSending && isWaitingForFirstChunk && !isGeneratingImage && !isGeneratingDocument && (
        <p className="typing-indicator">{statusMessage || 'Assistant is thinking…'}</p>
      )}
      <div ref={bottomRef} />
    </section>
  )
}
