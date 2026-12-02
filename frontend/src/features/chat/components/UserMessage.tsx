import { DocumentAttachment } from './DocumentAttachment'

interface UserMessageProps {
  content: string
  attachments?: string[]
  uploadedFiles?: File[]
}

export function UserMessage({ content, attachments = [], uploadedFiles = [] }: UserMessageProps) {
  return (
    <article className="message-row message-row-user">
      <div className="message-avatar message-avatar-user" role="img" aria-label="You">
        <svg viewBox="0 0 32 32" aria-hidden="true">
          <circle cx="16" cy="10" r="5" fill="currentColor" />
          <path d="M6 27c.6-6.3 4-10 10-10s9.4 3.7 10 10H6Z" fill="currentColor" />
        </svg>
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
