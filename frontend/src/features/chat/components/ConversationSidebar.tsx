import type { ChatConversationSummary } from '../model/chat'

interface ConversationSidebarProps {
  conversations: ChatConversationSummary[]
  activeConversationId: string | null
  disabled: boolean
  onCreate: () => void
  onSelect: (conversationId: string) => void
  onDelete: (conversationId: string) => void
}

export function ConversationSidebar({
  conversations,
  activeConversationId,
  disabled,
  onCreate,
  onSelect,
  onDelete,
}: ConversationSidebarProps) {
  return (
    <section className="conversation-history" aria-label="Recent conversations">
      <div className="conversation-history-heading">
        <span className="nav-label">Recents</span>
        <button
          className="new-chat-button"
          type="button"
          disabled={disabled}
          onClick={onCreate}
        >
          <span aria-hidden="true">＋</span>
          New chat
        </button>
      </div>
      {conversations.length === 0 ? (
        <p className="conversation-history-empty">No recent conversations</p>
      ) : (
        <ul className="conversation-list">
          {conversations.map((conversation) => (
            <li className="conversation-list-item" key={conversation.id}>
              <button
                className={`conversation-select${activeConversationId === conversation.id ? ' conversation-select-active' : ''}`}
                type="button"
                aria-current={activeConversationId === conversation.id ? 'page' : undefined}
                disabled={disabled}
                onClick={() => onSelect(conversation.id)}
                title={conversation.title}
              >
                {conversation.title}
              </button>
              <button
                className="conversation-delete"
                type="button"
                aria-label={`Delete ${conversation.title}`}
                disabled={disabled}
                onClick={() => onDelete(conversation.id)}
              >
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
