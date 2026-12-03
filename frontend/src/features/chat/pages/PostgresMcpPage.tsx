import { useCallback, useEffect, useState } from 'react'
import { NavLink } from 'react-router-dom'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import {
	getPostgresMcpSettings,
	type PostgresMcpSettings,
} from '../api/postgresMcpApi'
import { PostgresMcpSettingsPanel } from '../components/PostgresMcpSettings'
import { RobotAvatarIcon } from '../components/RobotAvatarIcon'

export function PostgresMcpPage() {
	const [settings, setSettings] = useState<PostgresMcpSettings | null>(null)
	const [loading, setLoading] = useState(true)
	const [showPostgresSettings, setShowPostgresSettings] = useState(false)
	const [error, setError] = useState<string | null>(null)

	useEffect(() => {
		let active = true
		async function loadSettings() {
			try {
				setSettings(await getPostgresMcpSettings())
			} catch (loadError) {
				if (active) setError(settingsErrorMessage(loadError))
			} finally {
				if (active) setLoading(false)
			}
		}
		void loadSettings()
		return () => {
			active = false
		}
	}, [])

	const handleSettingsChange = useCallback((value: PostgresMcpSettings) => {
		setSettings(value)
		setError(null)
	}, [])

	return (
		<div className="postgres-mcp-page">
			<header className="postgres-mcp-page-header">
				<NavLink to="/chat" className="postgres-mcp-page-brand">
					<RobotAvatarIcon />
					<span>AI Chat Box</span>
				</NavLink>
				<NavLink to="/chat" className="postgres-mcp-back-link">
					Back to chat
				</NavLink>
			</header>
			<main className="postgres-mcp-page-content">
				<div className="postgres-mcp-page-intro">
					<span>Account settings</span>
					<h1>MCP connections</h1>
					<p>
						Connect services that provide tools for your AI chats. Select PostgreSQL to enter
						your database details; the connection is tested before it is saved.
					</p>
				</div>
				<section className="mcp-connection-list" aria-labelledby="mcp-connection-list-heading">
					<div className="mcp-connection-list-heading">
						<h2 id="mcp-connection-list-heading">Available MCP services</h2>
					</div>
					<article className="mcp-connection-card">
						<div className="mcp-connection-icon" aria-hidden="true">PG</div>
						<div className="mcp-connection-description">
							<h3>PostgreSQL MCP</h3>
							<p>Connect your PostgreSQL database for read-only tools in your chats.</p>
						</div>
						<span
							className={`mcp-connection-status${settings?.connected ? ' is-connected' : ''}`}
							aria-live="polite"
						>
							{loading
								? 'Checking…'
								: error
									? 'Status unavailable'
									: settings?.connected
										? 'Connected'
										: 'Not connected'}
						</span>
						<button
							type="button"
							className="mcp-connection-action"
							onClick={() => setShowPostgresSettings(true)}
							disabled={loading}
						>
							{settings?.connected ? 'Manage' : 'Connect'}
						</button>
					</article>
					{error && <p className="system-prompt-error">{error}</p>}
				</section>
			</main>
			{showPostgresSettings && (
				<PostgresMcpSettingsPanel
					initialSettings={settings}
					onClose={() => setShowPostgresSettings(false)}
					onSettingsChange={handleSettingsChange}
				/>
			)}
		</div>
	)
}

function settingsErrorMessage(error: unknown): string {
	if (error instanceof ApiError && error.status === 503) {
		return 'PostgreSQL MCP is not configured on this server yet.'
	}
	return getErrorMessage(error)
}
