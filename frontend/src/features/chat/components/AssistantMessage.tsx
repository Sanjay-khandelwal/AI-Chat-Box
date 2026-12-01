import type { ChatReference } from '../model/chat'
import { MessageReferences } from './MessageReferences'
import { ResponseSection } from './ResponseSection'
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

  return (
    <article className="message-row message-row-assistant">
      <div className="message-avatar" aria-hidden="true">
        AI
      </div>
      <div className="message-content">
        <div className="assistant-sections">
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
