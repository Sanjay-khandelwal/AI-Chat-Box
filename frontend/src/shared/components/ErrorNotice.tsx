interface ErrorNoticeProps {
  message: string
  onDismiss: () => void
}

export function ErrorNotice({ message, onDismiss }: ErrorNoticeProps) {
  return (
    <div className="error-notice" role="alert">
      <span>{message}</span>
      <button type="button" aria-label="Dismiss error" onClick={onDismiss}>
        ×
      </button>
    </div>
  )
}
