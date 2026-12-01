import { openDocument } from '../utils/documentPreview'

interface DocumentAttachmentProps {
  name: string
  file?: File
  location?: string
}

function documentType(name: string): string {
  const extension = name.split('.').pop()?.toLowerCase()
  return extension === 'markdown' ? 'MD' : extension?.toUpperCase() ?? 'FILE'
}

export function DocumentAttachment({ name, file, location }: DocumentAttachmentProps) {
  const type = documentType(name)
  const label = file
    ? `Open ${name}${location ? ` at ${location}` : ''}`
    : `${name} is unavailable in this browser session`

  return (
    <button
      className="message-attachment"
      type="button"
      disabled={!file}
      aria-label={label}
      title={label}
      onClick={() => {
        if (file) {
          openDocument(file, location)
        }
      }}
    >
      <span className="message-attachment-type" aria-hidden="true">
        {type}
      </span>
      <span className="message-attachment-name">{name}</span>
    </button>
  )
}
