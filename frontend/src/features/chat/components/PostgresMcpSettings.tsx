import { useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import {
	deletePostgresMcpConnection,
	getPostgresMcpSettings,
	rotatePostgresMcpToken,
	savePostgresMcpConnection,
	type PostgresMcpSettings,
} from '../api/postgresMcpApi'

type ConnectionForm = {
	host: string
	port: string
	database: string
	username: string
	password: string
	sslmode: 'require' | 'disable'
}

function emptyConnectionForm(): ConnectionForm {
	return {
		host: '',
		port: '5432',
		database: '',
		username: '',
		password: '',
		sslmode: 'require',
	}
}

interface PostgresMcpSettingsPanelProps {
	initialSettings: PostgresMcpSettings | null
	onClose: () => void
	onSettingsChange: (settings: PostgresMcpSettings) => void
}

export function PostgresMcpSettingsPanel({
	initialSettings,
	onClose,
	onSettingsChange,
}: PostgresMcpSettingsPanelProps) {
	const [settings, setSettings] = useState<PostgresMcpSettings | null>(initialSettings)
	const [connection, setConnection] = useState<ConnectionForm>(emptyConnectionForm)
	const [connectionUrl, setConnectionUrl] = useState('')
	const [accessToken, setAccessToken] = useState('')
	const [confirmDisconnect, setConfirmDisconnect] = useState(false)
	const [busy, setBusy] = useState(initialSettings === null)
	const [error, setError] = useState<string | null>(null)
	const [notice, setNotice] = useState<string | null>(null)

	useEffect(() => {
		if (initialSettings !== null) {
			return
		}
		let active = true
		async function loadSettings() {
			try {
				const value = await getPostgresMcpSettings()
				setSettings(value)
				onSettingsChange(value)
			} catch (loadError) {
				if (active) setError(settingsErrorMessage(loadError))
			} finally {
				if (active) setBusy(false)
			}
		}
		void loadSettings()
		return () => {
			active = false
		}
	}, [initialSettings, onSettingsChange])

	async function saveConnection() {
		let databaseUrl: string
		try {
			databaseUrl = connectionUrl.trim() || buildPostgresUrl(connection)
		} catch (buildError) {
			setError(buildError instanceof Error ? buildError.message : 'Enter valid PostgreSQL connection details.')
			return
		}

		setBusy(true)
		setError(null)
		setNotice(null)
		try {
			const value = await savePostgresMcpConnection(databaseUrl)
			setSettings(value)
			onSettingsChange(value)
			setAccessToken(value.accessToken ?? '')
			setConnection(emptyConnectionForm())
			setConnectionUrl('')
			setNotice(
				value.accessToken
					? 'Connection verified and saved successfully. Copy this PostgreSQL-only token now; it is shown only once.'
					: 'Connection verified and updated. Your existing MCP token is unchanged.',
			)
		} catch (saveError) {
			setError(settingsErrorMessage(saveError))
		} finally {
			setBusy(false)
		}
	}

	async function rotateToken() {
		setBusy(true)
		setError(null)
		setNotice(null)
		try {
			const value = await rotatePostgresMcpToken()
			setSettings(value)
			onSettingsChange(value)
			setAccessToken(value.accessToken ?? '')
			setNotice('New PostgreSQL-only token created. Copy it now; it is only shown once.')
		} catch (rotateError) {
			setError(settingsErrorMessage(rotateError))
		} finally {
			setBusy(false)
		}
	}

	async function disconnect() {
		setBusy(true)
		setError(null)
		setNotice(null)
		try {
			await deletePostgresMcpConnection()
			const disconnectedSettings = {
				connected: false,
				tokenConfigured: false,
				mcpConfigured: settings?.mcpConfigured ?? false,
			}
			setSettings(disconnectedSettings)
			onSettingsChange(disconnectedSettings)
			setAccessToken('')
			setConnection(emptyConnectionForm())
			setConnectionUrl('')
			setConfirmDisconnect(false)
			setNotice('PostgreSQL connection and MCP token revoked.')
		} catch (disconnectError) {
			setError(settingsErrorMessage(disconnectError))
		} finally {
			setBusy(false)
		}
	}

	async function copyToken() {
		try {
			await navigator.clipboard.writeText(accessToken)
			setNotice('MCP token copied.')
		} catch {
			setError('Could not access the clipboard. Select and copy the token manually.')
		}
	}

	return createPortal(
		<div
			className="system-prompt-overlay"
			role="presentation"
			onMouseDown={(event) => {
				if (event.target === event.currentTarget && !busy) onClose()
			}}
		>
			<section
				className="system-prompt-panel postgres-mcp-settings-dialog"
				role="dialog"
				aria-modal="true"
				aria-labelledby="postgres-mcp-dialog-heading"
			>
				<header className="postgres-mcp-dialog-heading">
					<div>
						<span className="postgres-mcp-card-eyebrow">MCP connection</span>
						<h2 id="postgres-mcp-dialog-heading">PostgreSQL</h2>
					</div>
					<button type="button" onClick={onClose} disabled={busy} aria-label="Close settings">
						×
					</button>
				</header>
				<header className="postgres-mcp-card-heading">
					<div>
						<span className="postgres-mcp-card-eyebrow">Database connection</span>
						<h2 id="postgres-mcp-connection-heading">Your PostgreSQL database</h2>
					</div>
					<span className={`postgres-mcp-status${settings?.connected ? ' is-connected' : ''}`}>
						{busy && settings === null ? 'Loading' : settings?.connected ? 'Connected' : 'Not connected'}
					</span>
				</header>
				<p>
					Your connection details are encrypted and never shown again. The MCP service must be
					able to reach your database host; localhost refers to the service, not your computer.
				</p>
				{busy && settings === null && <p>Loading connection settings…</p>}
				{settings?.mcpConfigured ? (
					<div className="postgres-mcp-service-status">
						<strong>AI Chat Box MCP service</strong>
						<span>The service address is managed internally and is not shown here.</span>
						<span>Transport: Streamable HTTP</span>
						<span>Tools: list_tables, describe_table, query</span>
					</div>
				) : !busy ? (
					<p className="system-prompt-error">
						The PostgreSQL MCP service has not been configured by the administrator yet.
					</p>
				) : null}
				<div className="postgres-mcp-fields">
					<p className="postgres-mcp-form-intro">
						{settings?.connected
							? 'Enter new details to replace your saved connection.'
							: 'Enter the connection details from your PostgreSQL provider.'}
					</p>
					<label>
						Host
						<input
							autoComplete="off"
							value={connection.host}
							onChange={(event) => setConnection({ ...connection, host: event.target.value })}
							placeholder="db.example.com"
							disabled={busy}
						/>
					</label>
					<label>
						Port
						<input
							type="number"
							min="1"
							max="65535"
							value={connection.port}
							onChange={(event) => setConnection({ ...connection, port: event.target.value })}
							placeholder="5432"
							disabled={busy}
						/>
					</label>
					<label>
						Database name
						<input
							autoComplete="off"
							value={connection.database}
							onChange={(event) => setConnection({ ...connection, database: event.target.value })}
							placeholder="my_database"
							disabled={busy}
						/>
					</label>
					<label>
						Username
						<input
							autoComplete="username"
							value={connection.username}
							onChange={(event) => setConnection({ ...connection, username: event.target.value })}
							placeholder="database_user"
							disabled={busy}
						/>
					</label>
					<label>
						Password
						<input
							type="password"
							autoComplete="new-password"
							value={connection.password}
							onChange={(event) => setConnection({ ...connection, password: event.target.value })}
							placeholder="Database password"
							disabled={busy}
						/>
					</label>
					<label>
						SSL mode
						<select
							value={connection.sslmode}
							onChange={(event) => {
								const sslmode = event.target.value
								if (sslmode === 'require' || sslmode === 'disable') {
									setConnection({ ...connection, sslmode })
								}
							}}
							disabled={busy}
						>
							<option value="require">Require TLS (recommended)</option>
							<option value="disable">Disable TLS (local development only)</option>
						</select>
					</label>
					<p className="postgres-mcp-form-help">
						Use a host reachable from the MCP server. For local development, localhost works
						only when PostgreSQL and MCP run on the same machine. Use a database user with
						only the permissions you want MCP to have.
					</p>
				</div>
				<details className="postgres-mcp-advanced">
					<summary>Advanced: paste a connection URL instead</summary>
					<p className="postgres-mcp-form-help">
						If provided, this URL is used instead of the fields above.
					</p>
					<label className="postgres-mcp-url-label" htmlFor="postgres-mcp-url">
						PostgreSQL connection URL
					</label>
					<input
						id="postgres-mcp-url"
						type="password"
						autoComplete="new-password"
						value={connectionUrl}
						onChange={(event) => setConnectionUrl(event.target.value)}
						placeholder="postgres://user:password@db.example.com:5432/database?sslmode=require"
						disabled={busy}
					/>
				</details>
				{settings?.connected && (
					<p className="postgres-mcp-connected">
						This connection was verified when saved. Its URL is never shown again; enter new
						details to replace it.
					</p>
				)}
				{accessToken && (
					<div className="postgres-mcp-token">
						<label htmlFor="postgres-mcp-token">Legacy PostgreSQL-only bearer token</label>
						<textarea id="postgres-mcp-token" readOnly value={accessToken} />
						<button type="button" onClick={() => void copyToken()} disabled={busy}>
							Copy token
						</button>
					</div>
				)}
				{confirmDisconnect ? (
					<div className="postgres-mcp-confirm">
						<span>This revokes the connection and bearer token.</span>
						<button type="button" onClick={() => setConfirmDisconnect(false)} disabled={busy}>
							Keep connection
						</button>
						<button type="button" onClick={() => void disconnect()} disabled={busy}>
							{busy ? 'Disconnecting…' : 'Confirm disconnect'}
						</button>
					</div>
				) : (
					<div className="system-prompt-actions">
						<button type="button" onClick={onClose} disabled={busy}>
							Close
						</button>
						{settings?.connected && (
							<>
								<button type="button" onClick={() => setConfirmDisconnect(true)} disabled={busy}>
									Disconnect
								</button>
								<button type="button" onClick={() => void rotateToken()} disabled={busy}>
									Rotate token
								</button>
							</>
						)}
						<button
							type="button"
							onClick={() => void saveConnection()}
							disabled={
								busy ||
								(connectionUrl.trim() === '' &&
									(connection.host.trim() === '' ||
										connection.database.trim() === '' ||
										connection.username.trim() === ''))
							}
						>
							{busy ? 'Saving…' : settings?.connected ? 'Update connection' : 'Connect database'}
						</button>
					</div>
				)}
				{error && <p className="system-prompt-error">{error}</p>}
				{notice && <p className="postgres-mcp-notice">{notice}</p>}
			</section>
		</div>,
		document.body,
	)
}

function buildPostgresUrl(connection: ConnectionForm): string {
	const host = connection.host.trim()
	const database = connection.database.trim()
	const username = connection.username.trim()
	const port = Number(connection.port)

	if (!host || !database || !username) {
		throw new Error('Enter the host, database name, and username.')
	}
	if (!Number.isInteger(port) || port < 1 || port > 65535) {
		throw new Error('Port must be a number from 1 to 65535.')
	}
	if (/[/?#@]/.test(host) || host.includes('://')) {
		throw new Error('Enter only the database hostname or IP address in Host.')
	}

	const urlHost = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
	const url = new URL(
		`postgresql://${encodeURIComponent(username)}:${encodeURIComponent(connection.password)}@${urlHost}:${port}/${encodeURIComponent(database)}`,
	)
	url.searchParams.set('sslmode', connection.sslmode)
	return url.toString()
}

function settingsErrorMessage(error: unknown): string {
	if (error instanceof ApiError && error.status === 503) {
		return 'PostgreSQL MCP is not configured on this server yet.'
	}
	return getErrorMessage(error)
}
