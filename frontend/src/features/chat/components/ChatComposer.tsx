import { useLayoutEffect, useRef, useState, type ChangeEvent, type FormEvent } from 'react'
import { useChatStore } from '../store/chatStore'

const maxDocuments = 4
const maxDocumentBytes = 8 * 1024 * 1024
const maxMessageHeight = 120
const supportedDocument = /\.(pdf|docx|txt|md|markdown)$/i

export function ChatComposer() {
  const [message, setMessage] = useState('')
  const [documents, setDocuments] = useState<File[]>([])
  const [documentError, setDocumentError] = useState<string | null>(null)
  const [showCommands, setShowCommands] = useState(false)
  const [commandError, setCommandError] = useState<string | null>(null)
  const messageInputRef = useRef<HTMLTextAreaElement>(null)
  const isSending = useChatStore((state) => state.isSending)
  const isLoading = useChatStore((state) => state.isLoading)
  const hasActiveConversation = useChatStore((state) => state.activeConversation !== null)
  const isDisabled = isSending || isLoading || !hasActiveConversation
  const sendMessage = useChatStore((state) => state.sendMessage)

  useLayoutEffect(() => {
    const messageInput = messageInputRef.current
    if (!messageInput) {
      return
    }

    messageInput.style.height = 'auto'
    messageInput.style.height = `${Math.min(messageInput.scrollHeight, maxMessageHeight)}px`
    messageInput.style.overflowY = messageInput.scrollHeight > maxMessageHeight ? 'auto' : 'hidden'
  }, [message])

  function handleDocumentChange(event: ChangeEvent<HTMLInputElement>) {
    const selected = Array.from(event.currentTarget.files ?? [])
    event.currentTarget.value = ''
    setDocumentError(null)

    const nextDocuments = [...documents]
    for (const document of selected) {
      if (!supportedDocument.test(document.name)) {
        setDocumentError('Choose a PDF, DOCX, TXT, or Markdown document.')
        break
      }
      if (document.size > maxDocumentBytes) {
        setDocumentError('Each document must be 8 MB or smaller.')
        break
      }
      if (nextDocuments.length >= maxDocuments) {
        setDocumentError('Attach up to four documents at a time.')
        break
      }
      nextDocuments.push(document)
    }
    setDocuments(nextDocuments)
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!message.trim() || isDisabled) {
      return
    }
    if (/^\/image\s*$/i.test(message.trim())) {
      setCommandError('Add a description of the image you want to generate.')
      messageInputRef.current?.focus()
      return
    }

    void sendMessage(message, documents)
    setMessage('')
    setShowCommands(false)
    setDocuments([])
    setDocumentError(null)
    setCommandError(null)
  }

  return (
    <form className="composer" onSubmit={handleSubmit}>
      <label className="visually-hidden" htmlFor="chat-message">
        Message
      </label>
      {showCommands && (
        <div className="slash-command-menu" role="listbox" aria-label="Chat commands">
          <button
            type="button"
            role="option"
            onClick={() => {
              setMessage('/image ')
              setShowCommands(false)
              setCommandError(null)
              requestAnimationFrame(() => {
                const input = messageInputRef.current
                input?.focus()
                input?.setSelectionRange(input.value.length, input.value.length)
              })
            }}
          >
            <span className="slash-command-name">/image</span>
            <span className="slash-command-description">Generate an image from a prompt</span>
          </button>
        </div>
      )}
      <div className="document-picker">
        <label className="attach-button" htmlFor="chat-documents">
          Attach documents
        </label>
        <input
          id="chat-documents"
          className="visually-hidden"
          type="file"
          accept=".pdf,.docx,.txt,.md,.markdown"
          multiple
          disabled={isDisabled}
          onChange={handleDocumentChange}
        />
        <span className="document-hint">PDF, DOCX, TXT, Markdown · up to 4 files, 8 MB each</span>
      </div>
      {documents.length > 0 && (
        <ul className="selected-documents" aria-label="Selected documents">
          {documents.map((document, index) => (
            <li key={`${document.name}-${document.lastModified}-${index}`}>
              <span>{document.name}</span>
              <button
                type="button"
                aria-label={`Remove ${document.name}`}
                disabled={isDisabled}
                onClick={() => setDocuments((current) => current.filter((_, item) => item !== index))}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      {documentError && <p className="document-error" role="alert">{documentError}</p>}
      <textarea
        ref={messageInputRef}
        id="chat-message"
        value={message}
        onChange={(event) => {
          const nextMessage = event.target.value
          setMessage(nextMessage)
          setCommandError(null)
          setShowCommands(nextMessage === '/' || nextMessage.toLowerCase().startsWith('/i'))
        }}
        onKeyDown={(event) => {
          if (event.key === 'Enter' && !event.shiftKey) {
            event.preventDefault()
            event.currentTarget.form?.requestSubmit()
          }
        }}
        placeholder={/^\/image\b/i.test(message) ? 'Describe the image you want to generate...' : 'Ask anything...'}
        maxLength={4000}
        disabled={isDisabled}
        rows={1}
      />
      {commandError && <p className="document-error" role="alert">{commandError}</p>}
      <div className="composer-footer">
        <span className="composer-hint visually-hidden">
          {documents.length > 0
            ? 'Selected documents stay attached for follow-up questions'
            : 'Press Enter to send · Shift + Enter for a new line'}
        </span>
        <button className="send-button" type="submit" disabled={!message.trim() || isDisabled}>
          {isSending ? 'Thinking…' : 'Send'}
          <span aria-hidden="true">↑</span>
        </button>
      </div>
    </form>
  )
}
