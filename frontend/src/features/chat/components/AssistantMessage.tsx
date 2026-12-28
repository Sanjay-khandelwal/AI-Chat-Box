import { useState } from 'react'
import type { ChatDocument, ChatReference } from '../model/chat'
import { MessageReferences } from './MessageReferences'
import { ResponseSection } from './ResponseSection'
import { RobotAvatarIcon } from './RobotAvatarIcon'
import { splitResponseSections } from './responseSections'

interface AssistantMessageProps {
  content: string
  references?: ChatReference[]
  uploadedFiles?: File[]
  documents?: ChatDocument[]
}

export function AssistantMessage({
  content,
  references = [],
  uploadedFiles = [],
  documents = [],
}: AssistantMessageProps) {
  const sections = splitResponseSections(content)
  const [copyStatus, setCopyStatus] = useState<'idle' | 'copying' | 'copied' | 'error'>('idle')
  const [previewDocumentId, setPreviewDocumentId] = useState<string | null>(null)

  async function handleCopyResponse() {
    const responseText = content.trim()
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
        <div className="assistant-sections">
          {sections.map((section) => (
            <ResponseSection
              key={section.id}
              title={section.title}
              content={section.content}
            />
          ))}
        </div>
        {documents.length > 0 && (
          <ul className="message-attachments" aria-label="Generated documents">
            {documents.map((document) => (
              <li key={document.id}>
                {(() => {
                  const hasPDFPreview = document.format.toLowerCase() === 'pdf'
                  const isPreviewOpen = previewDocumentId === document.id
                  const previewId = `generated-document-preview-${document.id}`

                  return (
                    <>
                      <div className="generated-document-card">
                        <a
                          className="message-attachment generated-document-open"
                          href={`${document.url}?open=1`}
                          target="_blank"
                          rel="noopener noreferrer"
                          aria-label={`Open ${document.name} in a new tab`}
                        >
                          <span className={`message-attachment-type document-type-${document.format.toLowerCase()}`} aria-hidden="true">
                            {document.format === 'md' ? 'MD' : document.format.toUpperCase()}
                          </span>
                          <span className="generated-document-info">
                            <span className="message-attachment-name">{document.name}</span>
                            <span className="generated-document-hint">
                              {hasPDFPreview ? 'PDF document · Ready to preview' : `${document.format.toUpperCase()} document · Ready to open`}
                            </span>
                          </span>
                        </a>
                        <div className="generated-document-actions">
                          {hasPDFPreview && (
                            <button
                              className="generated-document-preview-toggle"
                              type="button"
                              aria-expanded={isPreviewOpen}
                              aria-controls={previewId}
                              onClick={() => setPreviewDocumentId(isPreviewOpen ? null : document.id)}
                            >
                              {isPreviewOpen ? 'Hide preview' : 'Preview PDF'}
                            </button>
                          )}
                          <a
                            className="generated-document-download"
                            href={`${document.url}?download=1`}
                            download={document.name}
                            aria-label={`Download ${document.name}`}
                          >
                            Download
                          </a>
                        </div>
                      </div>
                      {hasPDFPreview && isPreviewOpen && (
                        <iframe
                          id={previewId}
                          className="generated-document-preview"
                          src={`${document.url}?open=1#view=FitH`}
                          title={`PDF preview: ${document.name}`}
                          loading="lazy"
                        />
                      )}
                    </>
                  )
                })()}
              </li>
            ))}
          </ul>
        )}
        <MessageReferences references={references} uploadedFiles={uploadedFiles} />
      </div>
    </article>
  )
}
