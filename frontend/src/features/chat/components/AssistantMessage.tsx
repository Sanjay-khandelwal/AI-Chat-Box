import { useRef, useState } from 'react'
import type { ChatReference } from '../model/chat'
import { MessageReferences } from './MessageReferences'
import { ResponseSection } from './ResponseSection'
import { RobotAvatarIcon } from './RobotAvatarIcon'
import { splitResponseSections } from './responseSections'

interface AssistantMessageProps {
  content: string
  references?: ChatReference[]
  uploadedFiles?: File[]
}

export function AssistantMessage({
  content,
  references = [],
  uploadedFiles = [],
}: AssistantMessageProps) {
  const sections = splitResponseSections(content)
  const responseTextRef = useRef<HTMLDivElement>(null)
  const [copyStatus, setCopyStatus] = useState<'idle' | 'copying' | 'copied' | 'error'>('idle')

  async function handleCopyResponse() {
    const responseText = responseTextRef.current?.innerText.trim()
    if (!responseText) {
      setCopyStatus('error')
      return
    }

    setCopyStatus('copying')
    try {
      await navigator.clipboard.writeText(responseText)
      setCopyStatus('copied')
    } catch {
      setCopyStatus('error')
    }
  }

  return (
    <article className="message-row message-row-assistant">
      <div className="message-avatar message-avatar-assistant" role="img" aria-label="AI assistant">
        <span className="assistant-avatar-robot">
          <RobotAvatarIcon />
        </span>
      </div>
      <div className="message-content">
        <div className="assistant-message-actions">
          <button
            className="copy-response-button"
            type="button"
            disabled={!content.trim() || copyStatus === 'copying'}
            onClick={() => void handleCopyResponse()}
          >
            {copyStatus === 'copying' ? 'Copying…' : copyStatus === 'copied' ? 'Copied' : 'Copy response'}
          </button>
          {copyStatus === 'error' && (
            <span className="copy-response-error" role="alert">
              Could not copy. Check clipboard permissions.
            </span>
          )}
          <span className="visually-hidden" aria-live="polite">
            {copyStatus === 'copied' ? 'Response copied to clipboard.' : ''}
          </span>
        </div>
        <div className="assistant-sections" ref={responseTextRef}>
          {sections.map((section) => (
            <ResponseSection
              key={section.id}
              title={section.title}
              content={section.content}
            />
          ))}
        </div>
        <MessageReferences references={references} uploadedFiles={uploadedFiles} />
      </div>
    </article>
  )
}
