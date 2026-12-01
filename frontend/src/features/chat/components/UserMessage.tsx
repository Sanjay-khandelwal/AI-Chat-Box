interface UserMessageProps {
  content: string
  attachments?: string[]
}

export function UserMessage({ content, attachments = [] }: UserMessageProps) {
  return (
    <article className="message-row message-row-user">
      <div className="message-avatar" aria-hidden="true">
        Y
      </div>
      <div className="message-content">
        <div className="message-bubble">{content}</div>
        {attachments.length > 0 && (
          <p className="message-attachments">Attached: {attachments.join(', ')}</p>
        )}
      </div>
    </article>
  )
}
