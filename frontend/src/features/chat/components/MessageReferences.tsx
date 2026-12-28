import type { ChatReference } from '../model/chat'
import { DocumentAttachment } from './DocumentAttachment'

interface MessageReferencesProps {
  references: ChatReference[]
  uploadedFiles: File[]
}

export function MessageReferences({ references, uploadedFiles }: MessageReferencesProps) {
  if (references.length === 0) {
    return null
  }

  return (
    <section className="message-references-card" aria-label="Sources">
      <h3>Sources</h3>
      <ul>
        {references.map((reference) => {
          const file = uploadedFiles.find((uploadedFile) => uploadedFile.name === reference.name)
          return (
            <li key={reference.id}>
              <span className="reference-id">[{reference.id}]</span>
              <DocumentAttachment
                name={reference.name}
                file={file}
                location={reference.location}
              />
              <span className="reference-location">{reference.location}</span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
