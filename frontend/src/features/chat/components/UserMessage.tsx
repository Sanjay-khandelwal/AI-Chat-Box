import { DocumentAttachment } from './DocumentAttachment'
import type { ChatAudioAttachment } from '../model/chat'

interface UserMessageProps {
  content: string
  attachments?: string[]
  uploadedFiles?: File[]
  audio?: ChatAudioAttachment
}

function formatAudioDuration(seconds: number): string {
  const rounded = Math.max(0, Math.round(seconds))
  const minutes = Math.floor(rounded / 60)
  const remainder = rounded % 60
  return `${minutes}:${remainder.toString().padStart(2, '0')}`
}

export function UserMessage({ content, attachments = [], uploadedFiles = [], audio }: UserMessageProps) {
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
        {audio && (
          <div className="message-recording">
            <span className="message-recording-icon" aria-hidden="true">
              <svg viewBox="0 0 24 24">
                <rect x="9" y="2" width="6" height="12" rx="3" />
                <path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M8 22h8" />
              </svg>
            </span>
            <audio controls preload="metadata" src={audio.url}>
              <span>{audio.name}</span>
            </audio>
            <span className="message-recording-duration" aria-label="Recording duration">
              {formatAudioDuration(audio.durationSeconds)}
            </span>
          </div>
        )}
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
