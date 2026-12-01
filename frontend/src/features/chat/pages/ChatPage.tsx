import { useEffect } from 'react'
import { NavLink, useNavigate } from 'react-router-dom'
import { ErrorNotice } from '../../../shared/components/ErrorNotice'
import { useAuthStore } from '../../auth/store/authStore'
import { ConversationSidebar } from '../components/ConversationSidebar'
import { ChatComposer } from '../components/ChatComposer'
import { ChatTranscript } from '../components/ChatTranscript'
import { useChatStore } from '../store/chatStore'

export function ChatPage() {
  const conversations = useChatStore((state) => state.conversations)
  const activeConversation = useChatStore((state) => state.activeConversation)
  const streamingConversationId = useChatStore((state) => state.streamingConversationId)
  const streamingMessage = useChatStore((state) => state.streamingMessage)
  const isLoading = useChatStore((state) => state.isLoading)
  const isSending = useChatStore((state) => state.isSending)
  const statusMessage = useChatStore((state) => state.statusMessage)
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
          <span className="brand-mark" aria-hidden="true">
            ✦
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
        <div className="sidebar-note">
          <strong>Backend memory storage</strong>
          Accounts separate chats in memory. Users and history reset when the server restarts; uploaded files are not retained.
        </div>
      </aside>

      <main className="chat-workspace">
        <header className="topbar">
          <h1>Assistant</h1>
          <div className="connection-indicator">
            <span className="connection-dot" aria-hidden="true" />
            Gemini assistant
          </div>
        </header>

        <div className="chat-content">
          <h2 className="chat-heading">A clearer way to think</h2>
          <p className="chat-subheading">Ask a question and start a conversation.</p>
          {authError && <ErrorNotice message={authError} onDismiss={dismissAuthError} />}
          {error && <ErrorNotice message={error} onDismiss={dismissError} />}
          {!activeConversation && !isLoading && (
            <button className="new-chat-button" type="button" onClick={() => void initialize()}>
              Retry loading chats
            </button>
          )}
          <ChatTranscript messages={visibleMessages} isSending={isSending} statusMessage={statusMessage} />
          <ChatComposer key={activeConversation?.id ?? 'no-conversation'} />
        </div>
      </main>
    </div>
  )
}
