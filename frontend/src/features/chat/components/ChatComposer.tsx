import {
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
} from 'react'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import { transcribeAudio } from '../api/audioApi'
import { synthesizeVoiceText } from '../api/voiceApi'
import { VoiceConversation } from './VoiceConversation'
import { useChatStore } from '../store/chatStore'

const maxDocuments = 4
const maxDocumentBytes = 8 * 1024 * 1024
const maxMessageHeight = 120
const supportedDocument = /\.(pdf|docx|txt|md|markdown)$/i

function formatRecordingDuration(seconds: number): string {
  const rounded = Math.max(0, Math.floor(seconds))
  const minutes = Math.floor(rounded / 60)
  const remainder = rounded % 60
  return `${minutes}:${remainder.toString().padStart(2, '0')}`
}

export function ChatComposer() {
  const [message, setMessage] = useState('')
  const [responseMode, setResponseMode] = useState<'text' | 'text_voice'>('text')
  const [voiceResponseStatus, setVoiceResponseStatus] = useState<'idle' | 'speaking'>('idle')
  const [documents, setDocuments] = useState<File[]>([])
  const [documentError, setDocumentError] = useState<string | null>(null)
  const [showCommands, setShowCommands] = useState(false)
  const [commandError, setCommandError] = useState<string | null>(null)
  const [isRecording, setIsRecording] = useState(false)
  const [isStartingRecording, setIsStartingRecording] = useState(false)
  const [recordingDuration, setRecordingDuration] = useState(0)
  const [isTranscribing, setIsTranscribing] = useState(false)
  const [audioError, setAudioError] = useState<string | null>(null)
  const messageInputRef = useRef<HTMLTextAreaElement>(null)
  const recorderRef = useRef<MediaRecorder | null>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const recordingChunksRef = useRef<Blob[]>([])
  const recordingTimerRef = useRef<number | null>(null)
  const recordingStartedAtRef = useRef(0)
  const recordingUrlsRef = useRef<Set<string>>(new Set())
  const responseSpeechBufferRef = useRef('')
  const responseAudioQueueRef = useRef<string[]>([])
  const responseAudioUrlsRef = useRef<Set<string>>(new Set())
  const responseAudioRef = useRef<HTMLAudioElement | null>(null)
  const synthesisChainRef = useRef<Promise<void>>(Promise.resolve())
  const responseSpeechEpochRef = useRef(0)
  const startingRecordingRef = useRef(false)
  const isMountedRef = useRef(false)
  const isSending = useChatStore((state) => state.isSending)
  const isLoading = useChatStore((state) => state.isLoading)
  const hasActiveConversation = useChatStore((state) => state.activeConversation !== null)
  const activeConversationId = useChatStore((state) => state.activeConversation?.id ?? null)
  const isDisabled =
    isSending ||
    isLoading ||
    !hasActiveConversation ||
    isRecording ||
    isStartingRecording ||
    isTranscribing ||
    (responseMode === 'text_voice' && voiceResponseStatus === 'speaking')
  const sendMessage = useChatStore((state) => state.sendMessage)

  useEffect(() => {
    isMountedRef.current = true
    try {
      const savedMode = window.localStorage.getItem('ai-chat-box-response-mode')
      if (savedMode === 'text_voice') setResponseMode('text_voice')
    } catch {
      // The mode will remain on its default text setting.
    }
    return () => {
      isMountedRef.current = false
      if (recorderRef.current) {
        recorderRef.current.ondataavailable = null
        recorderRef.current.onerror = null
        recorderRef.current.onstop = null
        if (recorderRef.current.state !== 'inactive') {
          recorderRef.current.stop()
        }
      }
      streamRef.current?.getTracks().forEach((track) => track.stop())
      if (recordingTimerRef.current !== null) {
        window.clearInterval(recordingTimerRef.current)
        recordingTimerRef.current = null
      }
      responseAudioRef.current?.pause()
      responseAudioRef.current = null
      for (const url of responseAudioUrlsRef.current) URL.revokeObjectURL(url)
      responseAudioUrlsRef.current.clear()
      for (const url of recordingUrlsRef.current) URL.revokeObjectURL(url)
      recordingUrlsRef.current.clear()
    }
  }, [])

  useLayoutEffect(() => {
    const messageInput = messageInputRef.current
    if (!messageInput) {
      return
    }

    messageInput.style.height = 'auto'
    messageInput.style.height = `${Math.min(messageInput.scrollHeight, maxMessageHeight)}px`
    messageInput.style.overflowY = messageInput.scrollHeight > maxMessageHeight ? 'auto' : 'hidden'
  }, [message])

  function splitResponseSpeech(text: string, flush: boolean): string[] {
    responseSpeechBufferRef.current += text
    const complete: string[] = []
    const punctuation = /[.!?।\n]/
    let start = 0
    for (let index = 0; index < responseSpeechBufferRef.current.length; index += 1) {
      if (!punctuation.test(responseSpeechBufferRef.current[index])) continue
      if (responseSpeechBufferRef.current[index] !== '\n') {
        const next = responseSpeechBufferRef.current[index + 1]
        if (next && !/\s/.test(next)) continue
      }
      const sentence = responseSpeechBufferRef.current.slice(start, index + 1).trim()
      if (sentence) complete.push(sentence)
      start = index + 1
    }
    responseSpeechBufferRef.current = responseSpeechBufferRef.current.slice(start)
    if (flush) {
      const remainder = responseSpeechBufferRef.current.trim()
      if (remainder) complete.push(remainder)
      responseSpeechBufferRef.current = ''
    }
    return complete
  }

  function playNextResponseAudio() {
    const url = responseAudioQueueRef.current.shift()
    if (!url) {
      responseAudioRef.current = null
      setVoiceResponseStatus('idle')
      return
    }
    const audio = new Audio(url)
    responseAudioRef.current = audio
    setVoiceResponseStatus('speaking')
    audio.onended = () => {
      responseAudioUrlsRef.current.delete(url)
      URL.revokeObjectURL(url)
      if (responseAudioRef.current === audio) responseAudioRef.current = null
      playNextResponseAudio()
    }
    audio.onerror = () => {
      responseAudioUrlsRef.current.delete(url)
      URL.revokeObjectURL(url)
      if (responseAudioRef.current === audio) responseAudioRef.current = null
      playNextResponseAudio()
    }
    void audio.play()
  }

  function enqueueResponseAudio(text: string) {
    if (responseMode !== 'text_voice') return
    setVoiceResponseStatus('speaking')
    const epoch = responseSpeechEpochRef.current
    let voice = 'en_US-lessac-medium'
    try {
      voice = window.localStorage.getItem('ai-chat-box-assistant-voice') || voice
    } catch {
      // Use the default configured voice.
    }
    synthesisChainRef.current = synthesisChainRef.current
      .catch(() => undefined)
      .then(async () => {
        if (!isMountedRef.current) return
        if (epoch !== responseSpeechEpochRef.current) return
        const blob = await synthesizeVoiceText(text, voice)
        if (!isMountedRef.current) return
        if (epoch !== responseSpeechEpochRef.current) return
        const url = URL.createObjectURL(blob)
        responseAudioUrlsRef.current.add(url)
        responseAudioQueueRef.current.push(url)
        if (!responseAudioRef.current) playNextResponseAudio()
      })
  }

  function handleResponseChunk(chunk: string) {
    for (const sentence of splitResponseSpeech(chunk, false)) enqueueResponseAudio(sentence)
  }

  function handleResponseComplete(_reply: string) {
    for (const sentence of splitResponseSpeech('', true)) enqueueResponseAudio(sentence)
  }

  function cancelResponseVoice() {
    responseSpeechEpochRef.current += 1
    responseSpeechBufferRef.current = ''
    responseAudioQueueRef.current = []

    const audio = responseAudioRef.current
    responseAudioRef.current = null
    if (audio) {
      audio.onended = null
      audio.onerror = null
      audio.pause()
    }
    for (const url of responseAudioUrlsRef.current) URL.revokeObjectURL(url)
    responseAudioUrlsRef.current.clear()
    setVoiceResponseStatus('idle')
  }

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

    void sendMessage(
      message,
      documents,
      responseMode === 'text_voice'
        ? { onChunk: handleResponseChunk, onComplete: handleResponseComplete }
        : undefined,
    )
    setMessage('')
    setShowCommands(false)
    setDocuments([])
    setDocumentError(null)
    setCommandError(null)
    setAudioError(null)
  }

  async function transcribeAndSend(blob: Blob, mimeType: string, conversationId: string) {
    const extension = mimeType.includes('mp4')
      ? 'm4a'
      : mimeType.includes('ogg')
        ? 'ogg'
        : mimeType.includes('mpeg')
          ? 'mp3'
          : 'webm'
    const audio = new File([blob], `recording.${extension}`, { type: mimeType })
    setIsTranscribing(true)
    setAudioError(null)
    try {
      const transcript = (await transcribeAudio(audio)).trim()
      if (!isMountedRef.current) {
        return
      }
      if (!transcript) {
        setAudioError('No speech was detected. Try recording again.')
        return
      }
      if (useChatStore.getState().activeConversation?.id !== conversationId) {
        setAudioError('The active conversation changed. Record your message again.')
        return
      }

      const prompt = [message.trim(), transcript].filter(Boolean).join('\n')
      const durationSeconds =
        recordingStartedAtRef.current > 0
          ? (Date.now() - recordingStartedAtRef.current) / 1000
          : recordingDuration
      recordingStartedAtRef.current = 0
      const recordingUrl = URL.createObjectURL(blob)
      recordingUrlsRef.current.add(recordingUrl)
      const recordingFile = new File([blob], `recording.${extension}`, { type: mimeType })
      void sendMessage(prompt, documents, {
        ...(responseMode === 'text_voice'
          ? { onChunk: handleResponseChunk, onComplete: handleResponseComplete }
          : {}),
        recording: {
          file: recordingFile,
          name: recordingFile.name,
          url: recordingUrl,
          durationSeconds,
        },
      })
      setMessage('')
      setDocuments([])
      setDocumentError(null)
      setCommandError(null)
    } catch (error) {
      if (isMountedRef.current) {
        setAudioError(
          error instanceof ApiError && error.status === 413
            ? 'Audio recordings must be 25 MB or smaller.'
            : error instanceof ApiError && (error.status === 502 || error.status === 503)
              ? 'Local Whisper is unavailable. Check the whisper service and try again.'
              : getErrorMessage(error),
        )
      }
    } finally {
      if (isMountedRef.current) {
        setIsTranscribing(false)
      }
    }
  }

  async function handleRecordAudio() {
    setAudioError(null)
    if (isRecording) {
      if (recorderRef.current?.state === 'recording') {
        recorderRef.current.stop()
      }
      if (recordingTimerRef.current !== null) {
        window.clearInterval(recordingTimerRef.current)
        recordingTimerRef.current = null
      }
      setIsRecording(false)
      return
    }
    if (startingRecordingRef.current) {
      return
    }
    if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') {
      setAudioError('Audio recording is not supported by this browser.')
      return
    }

    startingRecordingRef.current = true
    setIsStartingRecording(true)
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ audio: true })
      if (!isMountedRef.current) {
        stream.getTracks().forEach((track) => track.stop())
        return
      }
      streamRef.current = stream
      const supportedTypes = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/webm']
      const mimeType = supportedTypes.find((type) => MediaRecorder.isTypeSupported(type))
      const recorder = new MediaRecorder(stream, mimeType ? { mimeType } : undefined)
      recordingChunksRef.current = []
      recorder.ondataavailable = (event) => {
        if (event.data.size > 0) {
          recordingChunksRef.current.push(event.data)
        }
      }
      recorder.onstop = () => {
        stream.getTracks().forEach((track) => track.stop())
        streamRef.current = null
        recorderRef.current = null
        if (!isMountedRef.current) {
          return
        }
        if (recordingTimerRef.current !== null) {
          window.clearInterval(recordingTimerRef.current)
          recordingTimerRef.current = null
        }
        setIsRecording(false)
        const type = recorder.mimeType || 'audio/webm'
        const recording = new Blob(recordingChunksRef.current, { type })
        recordingChunksRef.current = []
        if (recording.size > 0) {
          if (activeConversationId) {
            void transcribeAndSend(recording, type, activeConversationId)
          }
        } else {
          setAudioError('The recording was empty. Try again.')
        }
      }
      recorder.onerror = () => {
        recorder.onstop = null
        stream.getTracks().forEach((track) => track.stop())
        streamRef.current = null
        recorderRef.current = null
        recordingStartedAtRef.current = 0
        if (recordingTimerRef.current !== null) {
          window.clearInterval(recordingTimerRef.current)
          recordingTimerRef.current = null
        }
        if (!isMountedRef.current) {
          return
        }
        setIsRecording(false)
        setAudioError('Could not record audio. Check microphone permissions and try again.')
      }
      recorderRef.current = recorder
      recorder.start()
      recordingStartedAtRef.current = Date.now()
      setRecordingDuration(0)
      recordingTimerRef.current = window.setInterval(() => {
        if (recordingStartedAtRef.current > 0) {
          setRecordingDuration((Date.now() - recordingStartedAtRef.current) / 1000)
        }
      }, 250)
      setIsRecording(true)
    } catch {
      streamRef.current?.getTracks().forEach((track) => track.stop())
      streamRef.current = null
      if (isMountedRef.current) {
        setAudioError('Could not access the microphone. Check microphone permissions and try again.')
      }
    } finally {
      startingRecordingRef.current = false
      if (isMountedRef.current) {
        setIsStartingRecording(false)
      }
    }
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
          setAudioError(null)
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
      {audioError && <p className="audio-error" role="alert">{audioError}</p>}
      <div className="composer-footer">
        <span className="composer-hint visually-hidden">
          {documents.length > 0
            ? 'Selected documents stay attached for follow-up questions'
            : 'Press Enter to send · Shift + Enter for a new line'}
        </span>
        <label className="response-mode-picker">
          <span>Response mode</span>
          <select
            value={responseMode}
            disabled={isSending || voiceResponseStatus === 'speaking'}
            onChange={(event) => {
              const nextMode = event.target.value === 'text_voice' ? 'text_voice' : 'text'
              setResponseMode(nextMode)
              try {
                window.localStorage.setItem('ai-chat-box-response-mode', nextMode)
              } catch {
                // The selected mode still applies for this session.
              }
            }}
          >
            <option value="text">Text</option>
            <option value="text_voice">Text + Voice</option>
          </select>
        </label>
        {responseMode === 'text_voice' && voiceResponseStatus === 'speaking' && (
          <div className="response-mode-status" role="status" aria-live="polite">
            <span className="speaking-animation" aria-hidden="true">
              <i />
              <i />
              <i />
            </span>
            <span>Speaking</span>
            <button
              className="cancel-response-voice"
              type="button"
              aria-label="Cancel assistant voice"
              onClick={cancelResponseVoice}
            >
              Cancel
            </button>
          </div>
        )}
        <div className="composer-actions">
          {isRecording && (
            <div className="audio-recording-status" role="status" aria-live="polite">
              <span className="audio-recording-dot" aria-hidden="true" />
              <span>Recording</span>
              <time>{formatRecordingDuration(recordingDuration)}</time>
            </div>
          )}
          <VoiceConversation
            conversationId={activeConversationId}
            disabled={isDisabled}
          />
          <button
            className="audio-record-button"
            type="button"
            aria-label={
              isTranscribing
                ? 'Transcribing audio'
                : isStartingRecording
                  ? 'Starting audio recording'
                  : isRecording
                    ? 'Stop recording'
                    : 'Record audio'
            }
            aria-pressed={isRecording}
            disabled={isSending || isLoading || !hasActiveConversation || isStartingRecording || isTranscribing}
            onClick={() => void handleRecordAudio()}
          >
            <svg
              aria-hidden="true"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              {isRecording ? (
                <rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" stroke="none" />
              ) : (
                <>
                  <rect x="9" y="2" width="6" height="12" rx="3" />
                  <path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M8 22h8" />
                </>
              )}
            </svg>
          </button>
          <button className="send-button" type="submit" disabled={!message.trim() || isDisabled}>
            {isSending ? 'Thinking…' : 'Send'}
            <span aria-hidden="true">↑</span>
          </button>
        </div>
      </div>
    </form>
  )
}
