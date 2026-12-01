import type { ChatReference } from '../model/chat'

interface MessageReferencesProps {
  references: ChatReference[]
}

export function MessageReferences({ references }: MessageReferencesProps) {
  if (references.length === 0) {
    return null
  }

  return (
    <section className="message-references-card" aria-label="Sources">
      <h3>Sources</h3>
      <ul>
        {references.map((reference) => (
          <li key={reference.id}>
            <span className="reference-id">[{reference.id}]</span>
            <span>{reference.name}</span>
            <span className="reference-location">{reference.location}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}
