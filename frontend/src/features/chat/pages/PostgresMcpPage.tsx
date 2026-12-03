import { useCallback, useEffect, useState } from 'react'
import { NavLink } from 'react-router-dom'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import {
	getPostgresMcpSettings,
	type PostgresMcpSettings,
} from '../api/postgresMcpApi'
import {
	connectGoogleSheets,
	disconnectGoogleSheets,
	getGoogleSheetsSettings,
	listGoogleSpreadsheets,
	selectGoogleSpreadsheet,
	type GoogleSpreadsheet,
	type GoogleSheetsSettings,
} from '../api/googleSheetsApi'
import {
	getMCPAccessSettings,
	revokeMCPAccessToken,
	rotateMCPAccessToken,
	type MCPAccessSettings,
} from '../api/mcpAccessApi'
import { PostgresMcpSettingsPanel } from '../components/PostgresMcpSettings'
import { RobotAvatarIcon } from '../components/RobotAvatarIcon'

export function PostgresMcpPage() {
	const [settings, setSettings] = useState<PostgresMcpSettings | null>(null)
	const [loading, setLoading] = useState(true)
	const [showPostgresSettings, setShowPostgresSettings] = useState(false)
	const [error, setError] = useState<string | null>(null)
	const [googleSheets, setGoogleSheets] = useState<GoogleSheetsSettings | null>(null)
	const [googleSheetsLoading, setGoogleSheetsLoading] = useState(true)
	const [googleSheetsError, setGoogleSheetsError] = useState<string | null>(null)
	const [googleSheetsNotice, setGoogleSheetsNotice] = useState<string | null>(null)
	const [googleSheetsFile, setGoogleSheetsFile] = useState<File | null>(null)
	const [replacingGoogleSheetsKey, setReplacingGoogleSheetsKey] = useState(false)
	const [googleSheetsActionLoading, setGoogleSheetsActionLoading] = useState(false)
	const [spreadsheets, setSpreadsheets] = useState<GoogleSpreadsheet[]>([])
	const [spreadsheetPageToken, setSpreadsheetPageToken] = useState<string | undefined>()
	const [spreadsheetListLoading, setSpreadsheetListLoading] = useState(false)
	const [selectedSpreadsheetId, setSelectedSpreadsheetId] = useState('')
	const [mcpAccess, setMcpAccess] = useState<MCPAccessSettings | null>(null)
	const [mcpAccessLoading, setMcpAccessLoading] = useState(true)
	const [mcpAccessToken, setMcpAccessToken] = useState('')
	const [mcpAccessError, setMcpAccessError] = useState<string | null>(null)
	const [mcpAccessNotice, setMcpAccessNotice] = useState<string | null>(null)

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

	useEffect(() => {
		let active = true
		async function loadMCPAccessSettings() {
			try {
				setMcpAccess(await getMCPAccessSettings())
			} catch {
				if (active) setMcpAccessError('Could not load MCP client access status.')
			} finally {
				if (active) setMcpAccessLoading(false)
			}
		}
		void loadMCPAccessSettings()
		return () => {
			active = false
		}
	}, [])

	useEffect(() => {
		let active = true
		async function loadGoogleSheetsSettings() {
			try {
				const loadedSettings = await getGoogleSheetsSettings()
				if (!active) return
				setGoogleSheets(loadedSettings)
				setSelectedSpreadsheetId(loadedSettings.spreadsheetId ?? '')
				if (loadedSettings.configured) {
					try {
						const page = await listGoogleSpreadsheets()
						if (!active) return
						setSpreadsheets(page.spreadsheets)
						setSpreadsheetPageToken(page.nextPageToken)
						if (!loadedSettings.spreadsheetId && page.spreadsheets.length > 0) {
							setSelectedSpreadsheetId(page.spreadsheets[0].id)
						}
					} catch (loadError) {
						if (active) {
							setGoogleSheetsError(googleSheetsErrorMessage(loadError))
						}
					}
				}
			} catch {
				if (active) setGoogleSheetsError('Could not load Google Sheets connection status.')
			} finally {
				if (active) setGoogleSheetsLoading(false)
			}
		}
		void loadGoogleSheetsSettings()
		return () => {
			active = false
		}
	}, [])

	const handleSettingsChange = useCallback((value: PostgresMcpSettings) => {
		setSettings(value)
		setError(null)
	}, [])

	async function refreshSpreadsheets(pageToken?: string, resetSelection = false) {
		setSpreadsheetListLoading(true)
		setGoogleSheetsError(null)
		try {
			const page = await listGoogleSpreadsheets(pageToken)
			setSpreadsheets((current) => pageToken ? [...current, ...page.spreadsheets] : page.spreadsheets)
			setSpreadsheetPageToken(page.nextPageToken)
			setSelectedSpreadsheetId((current) => resetSelection
				? page.spreadsheets[0]?.id ?? ''
				: current || googleSheets?.spreadsheetId || page.spreadsheets[0]?.id || '')
		} catch (loadError) {
			setGoogleSheetsError(googleSheetsErrorMessage(loadError))
		} finally {
			setSpreadsheetListLoading(false)
		}
	}

	async function handleGoogleSheetsConnect() {
		if (!googleSheetsFile) {
			setGoogleSheetsError('Choose a service-account JSON file first.')
			return
		}
		setGoogleSheetsActionLoading(true)
		setGoogleSheetsError(null)
		setGoogleSheetsNotice(null)
		try {
			const connectedSettings = await connectGoogleSheets(await googleSheetsFile.text())
			setGoogleSheets(connectedSettings)
			setGoogleSheetsFile(null)
			setReplacingGoogleSheetsKey(false)
			setSelectedSpreadsheetId('')
			setGoogleSheetsNotice('Service account connected. Choose a spreadsheet below.')
			await refreshSpreadsheets(undefined, true)
		} catch (connectError) {
			setGoogleSheetsError(googleSheetsErrorMessage(connectError))
		} finally {
			setGoogleSheetsActionLoading(false)
		}
	}

	async function handleGoogleSpreadsheetSelect() {
		if (!selectedSpreadsheetId) return
		setGoogleSheetsActionLoading(true)
		setGoogleSheetsError(null)
		setGoogleSheetsNotice(null)
		try {
			const selectedSettings = await selectGoogleSpreadsheet(selectedSpreadsheetId)
			setGoogleSheets(selectedSettings)
			setGoogleSheetsNotice(`Connected to "${selectedSettings.spreadsheetName}".`)
		} catch (selectError) {
			setGoogleSheetsError(googleSheetsErrorMessage(selectError))
		} finally {
			setGoogleSheetsActionLoading(false)
		}
	}

	async function handleGoogleSheetsDisconnect() {
		setGoogleSheetsActionLoading(true)
		setGoogleSheetsError(null)
		setGoogleSheetsNotice(null)
		try {
			await disconnectGoogleSheets()
			setGoogleSheets({
				mcpConfigured: true,
				configured: false,
				connected: false,
			})
			setGoogleSheetsFile(null)
			setSpreadsheets([])
			setSelectedSpreadsheetId('')
			setGoogleSheetsNotice('Google Sheets disconnected.')
		} catch {
			setGoogleSheetsError('Could not disconnect Google Sheets.')
		} finally {
			setGoogleSheetsActionLoading(false)
		}
	}

	async function handleMCPTokenRotation() {
		setMcpAccessLoading(true)
		setMcpAccessError(null)
		setMcpAccessNotice(null)
		try {
			const settings = await rotateMCPAccessToken()
			setMcpAccess(settings)
			setMcpAccessToken(settings.accessToken ?? '')
			setMcpAccessNotice('New MCP token created. Copy it now; it is shown only once.')
		} catch {
			setMcpAccessError('Could not create an MCP client token.')
		} finally {
			setMcpAccessLoading(false)
		}
	}

	async function handleMCPTokenRevoke() {
		setMcpAccessLoading(true)
		setMcpAccessError(null)
		setMcpAccessNotice(null)
		try {
			await revokeMCPAccessToken()
			setMcpAccess((current) => current && { ...current, tokenConfigured: false })
			setMcpAccessToken('')
			setMcpAccessNotice('MCP client token revoked.')
		} catch {
			setMcpAccessError('Could not revoke the MCP client token.')
		} finally {
			setMcpAccessLoading(false)
		}
	}

	async function copyMCPToken() {
		try {
			await navigator.clipboard.writeText(mcpAccessToken)
			setMcpAccessNotice('MCP token copied.')
		} catch {
			setMcpAccessError('Could not access the clipboard. Select and copy the token manually.')
		}
	}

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
					<article className="mcp-connection-card">
						<div className="mcp-connection-icon" aria-hidden="true">GS</div>
						<div className="mcp-connection-description">
							<h3>Google Sheets</h3>
							<p>
								Upload your service-account JSON key, then select a spreadsheet it can access.
								The key is encrypted on the server and is not shown again.
							</p>
							{googleSheets?.serviceAccountEmail && (
								<p>Share sheets with: <code>{googleSheets.serviceAccountEmail}</code></p>
							)}
							{googleSheets?.connected && (
								<p>Connected spreadsheet: <strong>{googleSheets.spreadsheetName}</strong></p>
							)}
						</div>
						<span
							className={`mcp-connection-status${googleSheets?.connected ? ' is-connected' : ''}`}
							aria-live="polite"
						>
							{googleSheetsLoading
								? 'Checking…'
								: googleSheetsError
									? 'Status unavailable'
									: !googleSheets?.mcpConfigured
										? 'MCP not configured'
										: !googleSheets.configured
										? 'Not connected'
										: googleSheets.connected
											? 'Connected'
											: 'Choose a sheet'}
						</span>
						{googleSheets?.mcpConfigured ? (
						<div className="mcp-google-sheets-controls">
							{(!googleSheets.configured || replacingGoogleSheetsKey) ? (
								<>
									<label className="mcp-google-sheets-file" htmlFor="google-sheets-key-file">
										Service-account JSON
										<input
											id="google-sheets-key-file"
											type="file"
											accept=".json,application/json"
											onChange={(event) => setGoogleSheetsFile(event.target.files?.[0] ?? null)}
											disabled={googleSheetsActionLoading}
										/>
									</label>
									<button
										type="button"
										className="mcp-connection-action"
										onClick={() => void handleGoogleSheetsConnect()}
										disabled={!googleSheetsFile || googleSheetsActionLoading}
									>
										{googleSheets?.configured ? 'Replace key' : 'Connect key'}
									</button>
									{googleSheets?.configured && (
										<button
											type="button"
											className="mcp-connection-secondary"
											onClick={() => {
												setReplacingGoogleSheetsKey(false)
												setGoogleSheetsFile(null)
											}}
											disabled={googleSheetsActionLoading}
										>
											Cancel
										</button>
									)}
								</>
							) : (
								<>
									<label className="mcp-google-sheets-select" htmlFor="google-sheets-spreadsheet">
										Spreadsheet
										<select
											id="google-sheets-spreadsheet"
											value={selectedSpreadsheetId}
											onChange={(event) => setSelectedSpreadsheetId(event.target.value)}
											disabled={spreadsheetListLoading || googleSheetsActionLoading}
										>
											<option value="">Select a spreadsheet</option>
											{spreadsheets.map((spreadsheet) => (
												<option key={spreadsheet.id} value={spreadsheet.id}>{spreadsheet.name}</option>
											))}
										</select>
									</label>
									{!spreadsheetListLoading && spreadsheets.length === 0 && (
										<p className="mcp-google-sheets-empty">
											No spreadsheets found. Share one with the service-account email, then refresh.
										</p>
									)}
									<button
										type="button"
										className="mcp-connection-action"
										onClick={() => void handleGoogleSpreadsheetSelect()}
										disabled={!selectedSpreadsheetId || googleSheetsActionLoading}
									>
										{googleSheets.connected ? 'Change spreadsheet' : 'Connect spreadsheet'}
									</button>
									<button
										type="button"
										className="mcp-connection-secondary"
										onClick={() => void refreshSpreadsheets()}
										disabled={spreadsheetListLoading || googleSheetsActionLoading}
									>
										{spreadsheetListLoading ? 'Loading…' : 'Refresh list'}
									</button>
									{spreadsheetPageToken && (
										<button
											type="button"
											className="mcp-connection-secondary"
											onClick={() => void refreshSpreadsheets(spreadsheetPageToken)}
											disabled={spreadsheetListLoading || googleSheetsActionLoading}
										>
											Load more
										</button>
									)}
									<button
										type="button"
										className="mcp-connection-secondary"
										onClick={() => setReplacingGoogleSheetsKey(true)}
										disabled={googleSheetsActionLoading}
									>
										Manage connection
									</button>
									<button
										type="button"
										className="mcp-connection-secondary"
										onClick={() => {
											if (window.confirm('Disconnect this Google service account and selected spreadsheet?')) {
												void handleGoogleSheetsDisconnect()
											}
										}}
										disabled={googleSheetsActionLoading}
									>
										Disconnect
									</button>
								</>
							)}
						</div>
						) : (
							<p className="mcp-google-sheets-empty">
								The MCP server is not configured. Contact your server administrator.
							</p>
						)}
					</article>
					{googleSheetsError && <p className="system-prompt-error">{googleSheetsError}</p>}
						{googleSheetsNotice && <p className="postgres-mcp-notice">{googleSheetsNotice}</p>}
					<article className="mcp-connection-card">
						<div className="mcp-connection-icon" aria-hidden="true">MCP</div>
						<div className="mcp-connection-description">
							<h3>MCP client access</h3>
							<p>Create a bearer token for external MCP clients. It works with any provider connected above.</p>
						</div>
						<span
							className={`mcp-connection-status${mcpAccess?.tokenConfigured ? ' is-connected' : ''}`}
							aria-live="polite"
						>
							{mcpAccessLoading
								? 'Checking…'
								: mcpAccessError
									? 'Status unavailable'
									: mcpAccess?.tokenConfigured
										? 'Token configured'
										: 'No token'}
						</span>
						<button
							type="button"
							className="mcp-connection-action"
							onClick={() => void handleMCPTokenRotation()}
							disabled={mcpAccessLoading || !mcpAccess?.mcpConfigured}
						>
							{mcpAccess?.tokenConfigured ? 'Rotate token' : 'Create token'}
						</button>
						{mcpAccess?.tokenConfigured && (
							<button
								type="button"
								className="mcp-connection-action"
								onClick={() => {
									if (window.confirm('Revoke the MCP client token?')) {
										void handleMCPTokenRevoke()
									}
								}}
								disabled={mcpAccessLoading}
							>
								Revoke
							</button>
						)}
						{mcpAccessToken && (
							<div className="postgres-mcp-token">
								<label htmlFor="mcp-access-token">One-time MCP bearer token</label>
								<textarea id="mcp-access-token" readOnly value={mcpAccessToken} />
								<button type="button" onClick={() => void copyMCPToken()} disabled={mcpAccessLoading}>
									Copy token
								</button>
							</div>
						)}
					</article>
					{mcpAccessError && <p className="system-prompt-error">{mcpAccessError}</p>}
					{mcpAccessNotice && <p className="postgres-mcp-notice">{mcpAccessNotice}</p>}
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

function googleSheetsErrorMessage(error: unknown): string {
	if (error instanceof ApiError && error.status !== undefined && error.status >= 500) {
		return error.message
	}
	return getErrorMessage(error)
}
