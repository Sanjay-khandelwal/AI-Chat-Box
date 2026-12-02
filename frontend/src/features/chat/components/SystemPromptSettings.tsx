import { useState } from 'react'
import { createPortal } from 'react-dom'
import {
	getSystemPromptSettings,
	updateSystemPromptSettings,
	type SystemPromptSettings,
} from '../api/settingsApi'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'

export function SystemPromptSettingsPanel() {
	const [open, setOpen] = useState(false)
	const [settings, setSettings] = useState<SystemPromptSettings | null>(null)
	const [draft, setDraft] = useState('')
	const [busy, setBusy] = useState(false)
	const [error, setError] = useState<string | null>(null)

	function settingsErrorMessage(error: unknown): string {
		if (error instanceof ApiError && error.status === 404) {
			return 'System prompt settings are unavailable on this backend. Restart the backend and try again.'
		}
		return getErrorMessage(error)
	}

	async function openSettings() {
		setOpen(true)
		setBusy(true)
		setError(null)
		try {
			const value = await getSystemPromptSettings()
			setSettings(value)
			setDraft(value.systemPrompt)
		} catch (loadError) {
			setError(settingsErrorMessage(loadError))
		} finally {
			setBusy(false)
		}
	}

	async function save() {
		setBusy(true)
		setError(null)
		try {
			const value = await updateSystemPromptSettings(draft)
			setSettings(value)
			setOpen(false)
		} catch (saveError) {
			setError(settingsErrorMessage(saveError))
		} finally {
			setBusy(false)
		}
	}

	return (
		<>
			<button
				type="button"
				className="system-prompt-button"
				onClick={() => void openSettings()}
			>
				<span>System instructions</span>
				<span>{settings?.usesBasePrompt ? 'Default' : 'Custom'}</span>
			</button>
			{open &&
				createPortal(
					<div className="system-prompt-overlay" role="presentation">
						<section
							className="system-prompt-panel"
							role="dialog"
							aria-modal="true"
							aria-labelledby="system-prompt-heading"
						>
							<header>
								<div>
									<span className="nav-label">Connection settings</span>
									<h2 id="system-prompt-heading">Additional system instructions</h2>
								</div>
								<button type="button" onClick={() => setOpen(false)} aria-label="Close settings">
									×
								</button>
							</header>
							<p>
								Add account-specific instructions. The protected base technical-assistant
								instructions remain active.
							</p>
							<textarea
								value={draft}
								maxLength={settings?.maxPromptLength ?? 12_000}
								onChange={(event) => setDraft(event.target.value)}
								placeholder="Example: Prefer concise answers and include implementation examples..."
								disabled={busy || settings === null}
							/>
							<div className="system-prompt-meta">
								<span>{draft.length} / {settings?.maxPromptLength ?? 12_000}</span>
								<button type="button" onClick={() => setDraft('')} disabled={busy || settings === null}>
									Reset
								</button>
							</div>
							{busy && settings === null && <p>Loading saved instructions…</p>}
							{error && <p className="system-prompt-error">{error}</p>}
							<div className="system-prompt-actions">
								<button type="button" onClick={() => setOpen(false)} disabled={busy}>
									Cancel
								</button>
								<button type="button" onClick={() => void save()} disabled={busy || settings === null}>
									{busy ? 'Saving…' : 'Save instructions'}
								</button>
							</div>
						</section>
					</div>,
					document.body,
				)}
		</>
	)
}
