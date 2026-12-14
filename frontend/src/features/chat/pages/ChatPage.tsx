import { useEffect } from 'react'
import { NavLink, useNavigate } from 'react-router-dom'
import { ErrorNotice } from '../../../shared/components/ErrorNotice'
import { useAuthStore } from '../../auth/store/authStore'
import { CreditUsageCard } from '../components/CreditUsageCard'
import { SystemPromptSettingsPanel } from '../components/SystemPromptSettings'
import { ConversationSidebar } from '../components/ConversationSidebar'
import { ChatComposer } from '../components/ChatComposer'
import { ChatTranscript } from '../components/ChatTranscript'
import { RobotAvatarIcon } from '../components/RobotAvatarIcon'
import { VoiceConversation } from '../components/VoiceConversation'
import { useChatStore } from '../store/chatStore'

export function ChatPage() {
  const conversations = useChatStore((state) => state.conversations)
  const activeConversation = useChatStore((state) => state.activeConversation)
  const streamingConversationId = useChatStore((state) => state.streamingConversationId)
  const streamingMessage = useChatStore((state) => state.streamingMessage)
  const isLoading = useChatStore((state) => state.isLoading)
  const isSending = useChatStore((state) => state.isSending)
  const statusMessage = useChatStore((state) => state.statusMessage)
  const usageSummary = useChatStore((state) => state.usageSummary)
  const error = useChatStore((state) => state.error)
  const dismissError = useChatStore((state) => state.dismissError)
  const resetChat = useChatStore((state) => state.reset)
  const initialize = useChatStore((state) => state.initialize)
  const startConversation = useChatStore((state) => state.startConversation)
  const selectConversation = useChatStore((state) => state.selectConversation)
  const deleteConversation = useChatStore((state) => state.deleteConversation)
  const user = useAuthStore((state) => state.user)
  const authBusy = useAuthStore((state) => state.isBusy)
  const authError = useAuthStore((state) => state.error)
  const logout = useAuthStore((state) => state.logout)
  const dismissAuthError = useAuthStore((state) => state.dismissError)
  const navigate = useNavigate()
  const messages = activeConversation?.messages ?? []
  const visibleMessages =
    streamingConversationId === activeConversation?.id && streamingMessage
      ? [...messages, streamingMessage]
      : messages

  useEffect(() => {
    void initialize()
  }, [initialize])

  async function handleLogout() {
    if (await logout()) {
      resetChat()
      navigate('/login', { replace: true })
    }
  }

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <NavLink className="brand" to="/chat">
          <span className="brand-mark brand-mark-robot" role="img" aria-label="AI Chat Box">
            <RobotAvatarIcon />
          </span>
          <span>AI Chat Box</span>
        </NavLink>
        <ConversationSidebar
          conversations={conversations}
          activeConversationId={activeConversation?.id ?? null}
          disabled={isLoading || isSending}
          onCreate={() => void startConversation()}
          onSelect={(conversationId) => void selectConversation(conversationId)}
          onDelete={(conversationId) => void deleteConversation(conversationId)}
        />
        <div className="sidebar-account">
          <span title={user?.email}>{user?.email}</span>
          <button type="button" disabled={authBusy} onClick={() => void handleLogout()}>
            {authBusy ? 'Signing out…' : 'Sign out'}
          </button>
        </div>
        <SystemPromptSettingsPanel />
        <NavLink
          to="/settings/mcp-connections"
          className={({ isActive }) =>
            `sidebar-settings-link${isActive ? ' sidebar-settings-link-active' : ''}`
          }
        >
          <span>MCP connections</span>
          <span>Manage</span>
        </NavLink>
        {usageSummary && <CreditUsageCard summary={usageSummary} />}
        <div className="sidebar-note">
          <strong>PostgreSQL storage</strong>
          Chat history is saved per account. Uploaded files are processed for requests and not retained.
        </div>
      </aside>

      <main className="chat-workspace">
        <header className="topbar">
          <h1>{activeConversation?.title ?? 'Assistant'}</h1>
          <div className="connection-indicator">
            <span className="connection-dot" aria-hidden="true" />
            Gemini assistant
          </div>
          <VoiceConversation
            conversationId={activeConversation?.id ?? null}
            disabled={isLoading || isSending}
          />
        </header>

        <div className="chat-content">
          {authError && <ErrorNotice message={authError} onDismiss={dismissAuthError} />}
          {error && <ErrorNotice message={error} onDismiss={dismissError} />}
          {!activeConversation && !isLoading && (
            <button className="new-chat-button" type="button" onClick={() => void initialize()}>
              Retry loading chats
            </button>
          )}
          <ChatTranscript
            key={`transcript-${activeConversation?.id ?? 'none'}`}
            messages={visibleMessages}
            isSending={isSending}
            statusMessage={statusMessage}
          />
          <ChatComposer key={`composer-${activeConversation?.id ?? 'none'}`} />
        </div>
      </main>
    </div>
  )
}
