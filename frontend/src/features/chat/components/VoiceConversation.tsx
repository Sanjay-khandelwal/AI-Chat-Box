import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  connectVoiceSocket,
  getVoiceOptions,
  previewVoice,
  sendVoiceAudio,
  sendVoiceControl,
  type VoiceOption,
  type VoiceServerMessage,
} from '../api/voiceApi'
import { useChatStore } from '../store/chatStore'

type VoiceStatus =
  | 'idle'
  | 'connecting'
  | 'listening'
  | 'transcribing'
  | 'thinking'
  | 'generating_audio'
  | 'speaking'
  | 'stopping'

interface VoiceActivity {
  isSpeaking: boolean
  noiseFloor: number
  preRoll: Int16Array[]
  preRollSamples: number
  segment: Int16Array[]
  segmentSamples: number
  lastSpeechAt: number
}

interface VoiceConversationProps {
  conversationId: string | null
  disabled: boolean
}

const defaultSampleRate = 16_000
const silenceDurationMs = 800
const preRollDurationMs = 250
const maximumSegmentDurationSeconds = 30
function createVoiceActivity(): VoiceActivity {
  return {
    isSpeaking: false,
    noiseFloor: 0.005,
    preRoll: [],
    preRollSamples: 0,
    segment: [],
    segmentSamples: 0,
    lastSpeechAt: 0,
  }
}

function resample(input: Float32Array, inputRate: number, outputRate: number): Int16Array {
  const ratio = inputRate / outputRate
  const output = new Int16Array(Math.floor(input.length / ratio))
  for (let index = 0; index < output.length; index += 1) {
    let value: number
    if (ratio < 1) {
      const position = index * ratio
      const start = Math.floor(position)
      const fraction = position - start
      const next = Math.min(start + 1, input.length - 1)
      value = input[start] * (1 - fraction) + input[next] * fraction
    } else {
      const start = Math.floor(index * ratio)
      const end = Math.min(Math.floor((index + 1) * ratio), input.length)
      let sum = 0
      for (let sample = start; sample < end; sample += 1) {
        sum += input[sample]
      }
      value = end > start ? sum / (end - start) : 0
    }
    output[index] = Math.max(-1, Math.min(1, value)) * 0x7fff
  }
  return output
}

function encodeWav(chunks: Int16Array[], sampleCount: number, sampleRate: number): Blob {
  const buffer = new ArrayBuffer(44 + sampleCount * 2)
  const view = new DataView(buffer)
  const writeText = (offset: number, value: string) => {
    for (let index = 0; index < value.length; index += 1) {
      view.setUint8(offset + index, value.charCodeAt(index))
    }
  }

  writeText(0, 'RIFF')
  view.setUint32(4, 36 + sampleCount * 2, true)
  writeText(8, 'WAVE')
  writeText(12, 'fmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  writeText(36, 'data')
  view.setUint32(40, sampleCount * 2, true)

  let offset = 44
  for (const chunk of chunks) {
    for (const sample of chunk) {
      view.setInt16(offset, sample, true)
      offset += 2
    }
  }
  return new Blob([buffer], { type: 'audio/wav' })
}

function VoiceAvatar({ avatar, name }: { avatar: string; name: string }) {
  const isAmy = avatar === 'amy'
  const isRyan = avatar === 'ryan'
  const isAva = avatar === 'ava'
  const isEthan = avatar === 'ethan'
  const isConfigured = avatar === 'configured'
  const background = isAmy
    ? '#f7dde6'
    : isRyan
      ? '#dbeaf5'
      : isAva
        ? '#f5dfc9'
        : isEthan
          ? '#d7e4f5'
          : isConfigured
            ? '#eee7f5'
            : '#ddeee4'
  const shirt = isAmy ? '#c96b82' : isRyan ? '#497da3' : isAva ? '#cc8a55' : isEthan ? '#5c759f' : isConfigured ? '#80689c' : '#4f8066'
  const skin = isAmy ? '#efb99a' : isRyan ? '#a96f4f' : isAva ? '#edbe96' : isEthan ? '#b77b58' : isConfigured ? '#d0a17f' : '#d7ae88'
  const hair = isAmy ? '#7a4a34' : isRyan ? '#241f1d' : isAva ? '#a66b3f' : isEthan ? '#3a302d' : isConfigured ? '#5a4b69' : '#8a5f3b'

  return (
    <span className="voice-avatar" data-avatar={avatar} style={{ background }} aria-hidden="true">
      <svg viewBox="0 0 64 64" role="img" aria-label={`${name} voice sample`}>
        <circle cx="32" cy="25" r="15" fill={skin} />
        {isAmy ? (
          <>
            <path d="M15 28C14 14 21 6 32 6c12 0 19 9 17 22l-5 8V19H20v17z" fill={hair} />
            <path d="M20 18c4-7 15-10 24-2-6 1-10 4-13 8-4-3-7-5-11-6z" fill="#9a6548" />
            <circle cx="17" cy="36" r="2" fill="#d9a35c" />
            <circle cx="47" cy="36" r="2" fill="#d9a35c" />
          </>
        ) : isRyan ? (
          <>
            <path d="M17 21C18 11 24 7 32 7c9 0 15 5 16 14-3-3-6-5-10-6-7-2-14 1-21 6z" fill={hair} />
            <circle cx="20" cy="14" r="4" fill={hair} />
            <circle cx="26" cy="10" r="4" fill={hair} />
            <circle cx="33" cy="9" r="4" fill={hair} />
            <circle cx="40" cy="11" r="4" fill={hair} />
            <circle cx="45" cy="16" r="4" fill={hair} />
            <path d="M21 35c2 8 7 12 11 12 5 0 10-4 12-12-3 3-7 5-12 5-5 0-9-2-11-5z" fill="#332824" />
          </>
        ) : isAva ? (
          <>
            <circle cx="32" cy="9" r="7" fill={hair} />
            <path d="M15 27C15 13 22 7 32 7c11 0 18 8 17 21l-5 9V19H20v18z" fill={hair} />
            <path d="M21 18c5-7 15-8 22-2-7 1-12 4-15 8-3-2-5-4-7-6z" fill="#be7d50" />
            <circle cx="18" cy="34" r="2.2" fill="#d5a347" />
            <circle cx="46" cy="34" r="2.2" fill="#d5a347" />
          </>
        ) : isEthan ? (
          <>
            <path d="M17 21C18 12 24 7 32 7c9 0 15 5 16 14-6-4-12-5-16-5-5 0-10 2-15 5z" fill={hair} />
            <path d="M20 18c3-4 7-6 12-6 4 0 8 2 12 6-8-2-16-2-24 0z" fill="#514540" />
            <path d="M22 35c2 7 6 11 10 11 5 0 9-4 11-11-3 3-7 4-11 4-4 0-7-1-10-4z" fill="#60473b" />
          </>
        ) : (
          <>
            <path d="M17 22C18 11 25 7 33 7c8 0 14 5 15 15-7-5-13-7-20-6-5 1-8 3-11 6z" fill={hair} />
            <path d="M19 18c4-7 12-9 18-7-5 3-9 6-11 10z" fill="#b78255" />
            <path d="M35 11c5 1 9 5 11 9-4-2-8-3-12-3z" fill="#6f4c35" />
          </>
        )}
        <path d="M10 64c1-14 9-21 22-21s21 7 22 21z" fill={shirt} />
        <circle cx="26" cy="26" r="1.4" fill="#2f3934" />
        <circle cx="38" cy="26" r="1.4" fill="#2f3934" />
        {isRyan ? (
          <path d="M27 34c3 3 7 3 10 0" fill="none" stroke="#b67b69" strokeWidth="1.5" strokeLinecap="round" />
        ) : (
          <path d="M27 34c3 2 7 2 10 0" fill="none" stroke="#8d5d55" strokeWidth="1.5" strokeLinecap="round" />
        )}
      </svg>
    </span>
  )
}

export function VoiceConversation({ conversationId, disabled }: VoiceConversationProps) {
  const [status, setStatus] = useState<VoiceStatus>('idle')
  const [error, setError] = useState<string | null>(null)
  const [hasPlayback, setHasPlayback] = useState(false)
  const [isPlaying, setIsPlaying] = useState(false)
  const [voiceOptions, setVoiceOptions] = useState<VoiceOption[]>([])
  const [selectedVoiceId, setSelectedVoiceId] = useState('')
  const [voiceSettingsError, setVoiceSettingsError] = useState<string | null>(null)
  const [isPreviewingVoice, setIsPreviewingVoice] = useState(false)
  const visualizerRef = useRef<HTMLDivElement>(null)
  const socketRef = useRef<WebSocket | null>(null)
  const streamRef = useRef<MediaStream | null>(null)
  const contextRef = useRef<AudioContext | null>(null)
  const sourceRef = useRef<MediaStreamAudioSourceNode | null>(null)
  const processorRef = useRef<ScriptProcessorNode | null>(null)
  const silentGainRef = useRef<GainNode | null>(null)
  const playbackRef = useRef<HTMLAudioElement | null>(null)
  const previewAudioRef = useRef<HTMLAudioElement | null>(null)
  const previewUrlRef = useRef<string | null>(null)
  const playbackQueueRef = useRef<string[]>([])
  const playbackUrlsRef = useRef<Set<string>>(new Set())
  const activityRef = useRef<VoiceActivity>(createVoiceActivity())
  const conversationRef = useRef<string | null>(null)
  const sampleRateRef = useRef(defaultSampleRate)
  const maxAudioSizeRef = useRef(25 * 1024 * 1024)
  const interruptionEpochRef = useRef(0)
  const responseEpochRef = useRef(0)
  const mountedRef = useRef(false)
  const stopRequestedRef = useRef(false)
  const acceptingSpeechRef = useRef(true)

  useEffect(() => {
    mountedRef.current = true
    void getVoiceOptions()
      .then(({ voices, default_voice: defaultVoice }) => {
        if (!mountedRef.current) return
        setVoiceOptions(voices)
        let savedVoice: string | null = null
        try {
          savedVoice = window.localStorage.getItem('ai-chat-box-assistant-voice')
        } catch {
          setVoiceSettingsError('Saved voice preference could not be read in this browser.')
        }
        const selectedVoice = voices.find((voice) => voice.id === savedVoice)?.id ?? defaultVoice
        setSelectedVoiceId(selectedVoice)
      })
      .catch((loadError: unknown) => {
        if (!mountedRef.current) return
        setVoiceSettingsError(
          loadError instanceof Error ? loadError.message : 'Could not load assistant voices.',
        )
      })
    return () => {
      mountedRef.current = false
      stopCapture()
      clearPlayback()
      stopVoicePreview(false)
      socketRef.current?.close()
      socketRef.current = null
    }
  }, [])

  function clearPlayback() {
    const playback = playbackRef.current
    playbackRef.current = null
    if (playback) {
      playback.onended = null
      playback.onerror = null
      playback.onpause = null
      playback.pause()
    }
    playbackQueueRef.current = []
    for (const url of playbackUrlsRef.current) URL.revokeObjectURL(url)
    playbackUrlsRef.current.clear()
    if (mountedRef.current) setIsPlaying(false)
    if (mountedRef.current) setHasPlayback(false)
  }

  function stopVoicePreview(updateState = true) {
    const audio = previewAudioRef.current
    previewAudioRef.current = null
    if (audio) {
      audio.onended = null
      audio.onerror = null
      audio.pause()
    }
    if (previewUrlRef.current) {
      URL.revokeObjectURL(previewUrlRef.current)
      previewUrlRef.current = null
    }
    if (updateState && mountedRef.current) setIsPreviewingVoice(false)
  }

  async function handlePreviewVoice() {
    if (!selectedVoiceId) return
    stopVoicePreview()
    setVoiceSettingsError(null)
    setIsPreviewingVoice(true)
    try {
      const audioBlob = await previewVoice(selectedVoiceId)
      if (!mountedRef.current) return
      const audioUrl = URL.createObjectURL(audioBlob)
      const audio = new Audio(audioUrl)
      previewUrlRef.current = audioUrl
      previewAudioRef.current = audio
      const finishPreview = () => {
        if (previewAudioRef.current === audio) {
          previewAudioRef.current = null
          setIsPreviewingVoice(false)
        }
        if (previewUrlRef.current === audioUrl) {
          URL.revokeObjectURL(audioUrl)
          previewUrlRef.current = null
        }
      }
      audio.onended = finishPreview
      audio.onerror = () => {
        finishPreview()
        setVoiceSettingsError('Could not play this voice preview.')
      }
      await audio.play()
    } catch (previewError: unknown) {
      stopVoicePreview()
      setVoiceSettingsError(
        previewError instanceof Error ? previewError.message : 'Could not play this voice preview.',
      )
    }
  }

  function playNextAudio() {
    const audioUrl = playbackQueueRef.current.shift()
    if (!audioUrl) {
      playbackRef.current = null
      setIsPlaying(false)
      setHasPlayback(false)
      if (socketRef.current) {
        acceptingSpeechRef.current = true
        setStatus('listening')
      }
      return
    }

    const playback = new Audio(audioUrl)
    playbackRef.current = playback
    playback.onplay = () => {
      if (mountedRef.current) {
        setIsPlaying(true)
        if (socketRef.current) setStatus('speaking')
      }
    }
    playback.onpause = () => {
      if (mountedRef.current) setIsPlaying(false)
    }
    playback.onended = () => {
      if (!mountedRef.current) return
      playbackUrlsRef.current.delete(audioUrl)
      URL.revokeObjectURL(audioUrl)
      playbackRef.current = null
      setIsPlaying(false)
      if (playbackQueueRef.current.length > 0) {
        playNextAudio()
      } else {
        setHasPlayback(false)
        if (socketRef.current) {
          acceptingSpeechRef.current = true
          setStatus('listening')
        }
      }
    }
    playback.onerror = () => {
      if (!mountedRef.current) return
      playbackUrlsRef.current.delete(audioUrl)
      URL.revokeObjectURL(audioUrl)
      playbackRef.current = null
      setError('Could not play the assistant audio response.')
      if (playbackQueueRef.current.length > 0) {
        playNextAudio()
      } else {
        setHasPlayback(false)
        setIsPlaying(false)
        if (socketRef.current) setStatus('listening')
      }
    }
    setHasPlayback(true)
    setStatus('speaking')
    void playback.play().catch(() => {
      if (mountedRef.current) {
        setIsPlaying(false)
        setError('Could not play the assistant audio response.')
      }
    })
  }

  function stopCapture() {
    if (processorRef.current) {
      processorRef.current.onaudioprocess = null
      processorRef.current.disconnect()
      processorRef.current = null
    }
    sourceRef.current?.disconnect()
    sourceRef.current = null
    silentGainRef.current?.disconnect()
    silentGainRef.current = null
    streamRef.current?.getTracks().forEach((track) => track.stop())
    streamRef.current = null
    const context = contextRef.current
    contextRef.current = null
    if (context && context.state !== 'closed') {
      void context.close()
    }
  }

  function sendSegment(activity: VoiceActivity) {
    if (activity.segmentSamples < sampleRateRef.current / 5) {
      activity.segment = []
      activity.segmentSamples = 0
      activity.isSpeaking = false
      return
    }

    const wav = encodeWav(activity.segment, activity.segmentSamples, sampleRateRef.current)
    activity.segment = []
    activity.segmentSamples = 0
    activity.isSpeaking = false
    activity.preRoll = []
    activity.preRollSamples = 0

    if (wav.size > maxAudioSizeRef.current) {
      setError('That speech segment is too large. Try a shorter utterance.')
      return
    }
    const socket = socketRef.current
    if (!socket || socket.readyState !== WebSocket.OPEN) {
      setError('The voice connection is unavailable.')
      return
    }
    try {
      sendVoiceAudio(socket, wav)
      acceptingSpeechRef.current = false
      setStatus('transcribing')
    } catch (sendError) {
      setError(sendError instanceof Error ? sendError.message : 'Could not send the audio segment.')
    }
  }

  function startCapture(stream: MediaStream) {
    const context = contextRef.current ?? new AudioContext()
    contextRef.current = context
    const source = context.createMediaStreamSource(stream)
    const processor = context.createScriptProcessor(4096, 1, 1)
    const silentGain = context.createGain()
    silentGain.gain.value = 0
    source.connect(processor)
    processor.connect(silentGain)
    silentGain.connect(context.destination)
    sourceRef.current = source
    processorRef.current = processor
    silentGainRef.current = silentGain

    processor.onaudioprocess = (event) => {
      if (!mountedRef.current) return
      const input = event.inputBuffer.getChannelData(0)
      let sumSquares = 0
      for (const value of input) {
        sumSquares += value * value
      }
      const rms = Math.sqrt(sumSquares / input.length)
      const level = 0.25 + Math.min(0.75, rms * 13.5)
      visualizerRef.current?.style.setProperty('--voice-level', level.toFixed(2))
      visualizerRef.current?.style.setProperty('--orb-scale', (1 + level * 0.12).toFixed(2))
      if (!acceptingSpeechRef.current) return
      const samples = resample(input, context.sampleRate, sampleRateRef.current)
      const activity = activityRef.current
      const now = performance.now()
      const speechThreshold = Math.max(0.012, Math.min(0.05, activity.noiseFloor * 3))

      if (!activity.isSpeaking) {
        activity.preRoll.push(samples)
        activity.preRollSamples += samples.length
        const preRollLimit = Math.floor(sampleRateRef.current * preRollDurationMs / 1000)
        while (activity.preRollSamples > preRollLimit && activity.preRoll.length > 0) {
          activity.preRollSamples -= activity.preRoll.shift()?.length ?? 0
        }
        if (rms < speechThreshold) {
          activity.noiseFloor = activity.noiseFloor * 0.95 + rms * 0.05
          return
        }
        activity.isSpeaking = true
        activity.lastSpeechAt = now
        activity.segment = [...activity.preRoll]
        activity.segmentSamples = activity.preRollSamples
        activity.preRoll = []
        activity.preRollSamples = 0
        interruptionEpochRef.current += 1
        clearPlayback()
        const socket = socketRef.current
        if (socket) sendVoiceControl(socket, 'interrupt')
        setError(null)
        setStatus('listening')
      } else {
        activity.segment.push(samples)
        activity.segmentSamples += samples.length
        if (rms >= speechThreshold * 0.6) {
          activity.lastSpeechAt = now
        }
      }

      const segmentDuration = activity.segmentSamples / sampleRateRef.current
      if (
        now - activity.lastSpeechAt >= silenceDurationMs ||
        segmentDuration >= maximumSegmentDurationSeconds
      ) {
        sendSegment(activity)
      }
    }
  }

  function handleServerMessage(message: VoiceServerMessage) {
    if (!mountedRef.current) return
    const activeConversationId = conversationRef.current
    switch (message.type) {
      case 'session_started':
        if (typeof message.audio_sample_rate === 'number' && message.audio_sample_rate > 0) {
          sampleRateRef.current = message.audio_sample_rate
        }
        if (typeof message.max_audio_size === 'number' && message.max_audio_size > 0) {
          maxAudioSizeRef.current = message.max_audio_size
        }
        return
      case 'final_transcript':
        if (activeConversationId && message.transcript) {
          responseEpochRef.current = interruptionEpochRef.current
          useChatStore.getState().startVoiceTurn(activeConversationId, message.transcript)
          setStatus('thinking')
        }
        return
      case 'ai_response_chunk':
        if (activeConversationId && message.text) {
          useChatStore.getState().appendVoiceResponseChunk(activeConversationId, message.text)
        }
        return
      case 'ai_response_complete':
        if (activeConversationId) {
          useChatStore.getState().finishVoiceTurn(
            activeConversationId,
            false,
            message.references,
          )
        }
        return
      case 'processing_status':
        if (message.status === 'transcribing') {
          acceptingSpeechRef.current = false
          setStatus('transcribing')
        }
        if (message.status === 'generating_response') {
          acceptingSpeechRef.current = false
          setStatus('thinking')
        }
        if (message.status === 'generating_audio') {
          acceptingSpeechRef.current = false
          setStatus('generating_audio')
        }
        if (message.status === 'complete') {
          const isPlaybackActive =
            playbackRef.current !== null ||
            playbackQueueRef.current.length > 0
          acceptingSpeechRef.current = !isPlaybackActive
          setStatus(isPlaybackActive ? 'speaking' : 'listening')
        }
        if (message.status === 'interrupted') {
          acceptingSpeechRef.current = true
          if (activeConversationId) {
            useChatStore.getState().finishVoiceTurn(activeConversationId, true)
          }
          setStatus('listening')
        }
        return
      case 'audio_response':
        if (message.data) {
          if (responseEpochRef.current !== interruptionEpochRef.current) return
          try {
            const bytes = Uint8Array.from(atob(message.data), (character) => character.charCodeAt(0))
            const audioUrl = URL.createObjectURL(
              new Blob([bytes], { type: message.mime_type || 'audio/wav' }),
            )
            playbackUrlsRef.current.add(audioUrl)
            playbackQueueRef.current.push(audioUrl)
            setHasPlayback(true)
            if (!playbackRef.current) playNextAudio()
          } catch {
            setError('The assistant audio response was invalid.')
          }
        }
        return
      case 'error':
        acceptingSpeechRef.current = true
        if (activeConversationId) {
          useChatStore.getState().finishVoiceTurn(activeConversationId, true)
        }
        setError(message.error || 'Voice processing failed. Try again.')
        if (socketRef.current) setStatus('listening')
        return
      case 'session_ended':
        finishSession()
        return
      case 'partial_transcript':
        return
      default:
        setError('The voice service sent an unsupported message.')
    }
  }

  function finishSession() {
    stopRequestedRef.current = true
    const conversation = conversationRef.current
    if (conversation) {
      useChatStore.getState().finishVoiceTurn(conversation, true)
    }
    stopCapture()
    clearPlayback()
    visualizerRef.current?.style.setProperty('--voice-level', '0.12')
    visualizerRef.current?.style.setProperty('--orb-scale', '1')
    socketRef.current?.close()
    socketRef.current = null
    conversationRef.current = null
    activityRef.current = createVoiceActivity()
    if (mountedRef.current) setStatus('idle')
  }

  async function startSession() {
    if (!conversationId || !selectedVoiceId || disabled || status !== 'idle') return
    stopVoicePreview()
    setError(null)
    setStatus('connecting')
    stopRequestedRef.current = false
    conversationRef.current = conversationId

    try {
      if (!navigator.mediaDevices?.getUserMedia || typeof AudioContext === 'undefined') {
        throw new Error('Microphone capture is not supported by this browser.')
      }
      let context: AudioContext
      try {
        context = new AudioContext({ sampleRate: defaultSampleRate })
      } catch {
        context = new AudioContext()
      }
      contextRef.current = context
      await context.resume()
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: {
          channelCount: 1,
          echoCancellation: true,
          noiseSuppression: true,
          autoGainControl: true,
        },
      })
      if (!mountedRef.current) {
        stream.getTracks().forEach((track) => track.stop())
        return
      }
      streamRef.current = stream
      const socket = await connectVoiceSocket(conversationId, selectedVoiceId, handleServerMessage, () => {
        if (!mountedRef.current) return
        if (stopRequestedRef.current) {
          finishSession()
        } else {
          const activeId = conversationRef.current
          if (activeId) useChatStore.getState().finishVoiceTurn(activeId, true)
          stopCapture()
          clearPlayback()
          socketRef.current = null
          conversationRef.current = null
          activityRef.current = createVoiceActivity()
          setStatus('idle')
          setError('The voice connection ended unexpectedly.')
        }
      })
      if (!mountedRef.current) {
        socket.close()
        return
      }
      socketRef.current = socket
      startCapture(stream)
      acceptingSpeechRef.current = true
      setStatus('listening')
    } catch (startError) {
      stopCapture()
      socketRef.current?.close()
      socketRef.current = null
      conversationRef.current = null
      activityRef.current = createVoiceActivity()
      if (mountedRef.current) {
        setStatus('idle')
        setError(startError instanceof Error ? startError.message : 'Could not start the voice session.')
      }
    }
  }

  function stopSession() {
    const socket = socketRef.current
    if (!socket) {
      finishSession()
      return
    }
    stopRequestedRef.current = true
    setStatus('stopping')
    stopCapture()
    const activity = activityRef.current
    if (activity.isSpeaking) sendSegment(activity)
    sendVoiceControl(socket, 'session_ended')
  }

  function togglePlayback() {
    const playback = playbackRef.current
    if (!playback) return
    if (playback.paused) {
      void playback.play().catch(() => setError('Could not play the assistant audio response.'))
    } else {
      playback.pause()
      if (socketRef.current) setStatus('listening')
    }
  }

  const isActive = status !== 'idle'
  const voiceButtonLabel = isActive ? 'Stop voice conversation' : 'Start voice conversation'
  const statusLabel: Record<VoiceStatus, string> = {
    idle: 'Voice assistant',
    connecting: 'Connecting…',
    listening: 'Listening',
    transcribing: 'Transcribing segment…',
    thinking: 'Generating response…',
    generating_audio: 'Preparing speech…',
    speaking: 'Assistant speaking',
    stopping: 'Finishing session…',
  }

  return (
    <>
    <div className={`voice-assistant-controls${isActive ? ' voice-assistant-active' : ''}`}>
      {hasPlayback && (
        <button
          className="voice-playback-button"
          type="button"
          aria-label={isPlaying ? 'Pause assistant audio' : 'Play assistant audio'}
          onClick={togglePlayback}
        >
          {isPlaying ? 'Pause reply' : 'Play reply'}
        </button>
      )}
      {isActive && (
        <span className="voice-assistant-status" role="status" aria-live="polite">
          <span className="voice-assistant-status-dot" aria-hidden="true" />
          {statusLabel[status]}
        </span>
      )}
      <button
        className={`voice-assistant-button${isActive ? ' voice-assistant-button-active' : ''}`}
        type="button"
        aria-label={voiceButtonLabel}
        aria-pressed={isActive}
        title={voiceButtonLabel}
        disabled={
          status === 'connecting' ||
          status === 'stopping' ||
          (status === 'idle' && (disabled || !selectedVoiceId))
        }
        onClick={() => (isActive ? stopSession() : void startSession())}
      >
        {isActive ? (
          <svg viewBox="0 0 24 24" fill="none" aria-hidden="true">
            <rect x="7" y="7" width="10" height="10" rx="2" fill="currentColor" />
          </svg>
        ) : (
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <path d="M3 14v-3a9 9 0 0 1 18 0v3" />
            <path d="M3 15a2 2 0 0 1 2-2h1v6H5a2 2 0 0 1-2-2zM21 15a2 2 0 0 0-2-2h-1v6h1a2 2 0 0 0 2-2z" />
          </svg>
        )}
      </button>
      {error && <span className="voice-assistant-error" role="alert">{error}</span>}
    <details className="voice-style-picker">
      <summary
        className="voice-style-picker-toggle"
        aria-label="Choose assistant voice and preview"
        title="Choose assistant voice and preview"
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.8"
          strokeLinecap="round"
          aria-hidden="true"
        >
          <path d="M4 7h9m4 0h3M4 17h3m4 0h9" />
          <circle cx="15" cy="7" r="2" fill="white" />
          <circle cx="9" cy="17" r="2" fill="white" />
        </svg>
      </summary>
      <div className="voice-style-popover">
        <div className="voice-style-heading">
          <div>
            <span className="voice-style-eyebrow">Choose a voice</span>
            <strong>Assistant voice</strong>
          </div>
          <span className="voice-style-count">{voiceOptions.length} styles</span>
        </div>
        <div className="voice-option-list" role="radiogroup" aria-label="Assistant voice">
          {voiceOptions.map((voice) => (
            <button
              key={voice.id}
              className={`voice-option-card${selectedVoiceId === voice.id ? ' voice-option-card-selected' : ''}`}
              type="button"
              role="radio"
              aria-checked={selectedVoiceId === voice.id}
              disabled={isActive}
              onClick={() => {
                stopVoicePreview()
                setSelectedVoiceId(voice.id)
                setVoiceSettingsError(null)
                try {
                  window.localStorage.setItem('ai-chat-box-assistant-voice', voice.id)
                } catch {
                  setVoiceSettingsError('Voice choice could not be saved in this browser.')
                }
              }}
            >
              <VoiceAvatar avatar={voice.avatar} name={voice.name} />
              <span className="voice-option-copy">
                <strong>{voice.name}</strong>
                <span>{voice.style}</span>
              </span>
              <span className="voice-option-check" aria-hidden="true">
                {selectedVoiceId === voice.id ? '✓' : ''}
              </span>
            </button>
          ))}
        </div>
        <button
          className="voice-preview-button"
          type="button"
          disabled={!selectedVoiceId || isPreviewingVoice}
          onClick={() => void handlePreviewVoice()}
        >
          {isPreviewingVoice ? 'Playing preview…' : '▶ Preview voice'}
        </button>
        {isActive && <span className="voice-style-note">Changes apply to the next session.</span>}
        {voiceSettingsError && <span className="voice-assistant-error" role="alert">{voiceSettingsError}</span>}
      </div>
    </details>
    </div>
    {isActive && createPortal(
      <div className="voice-orb-stage" aria-hidden="true">
        <div ref={visualizerRef} className={`voice-orb voice-orb-${status}`}>
          <span className="voice-orb-core">
            <span className="voice-orb-bars">
              <span />
              <span />
              <span />
              <span />
              <span />
              <span />
              <span />
            </span>
          </span>
        </div>
        <span className="voice-orb-caption">{statusLabel[status]}</span>
      </div>,
      document.body,
    )}
    </>
  )
}
