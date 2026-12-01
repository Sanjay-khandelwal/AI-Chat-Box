import { DocumentAttachment } from './DocumentAttachment'

interface UserMessageProps {
  content: string
  attachments?: string[]
  uploadedFiles?: File[]
}

export function UserMessage({ content, attachments = [], uploadedFiles = [] }: UserMessageProps) {
  return (
    <article className="message-row message-row-user">
      <div className="message-avatar" aria-hidden="true">
        Y
      </div>
      <div className="message-content">
        <div className="message-bubble">{content}</div>
        {attachments.length > 0 && (
          <ul className="message-attachments" aria-label="Attached files">
            {attachments.map((name, index) => (
              <li key={`${name}-${index}`}>
                <DocumentAttachment name={name} file={uploadedFiles[index]} />
              </li>
            ))}
          </ul>
        )}
      </div>
    </article>
  )
}
