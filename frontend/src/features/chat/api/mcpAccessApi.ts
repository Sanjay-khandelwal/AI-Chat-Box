import { deleteResource, getJson, postJson } from '../../../shared/api/apiClient'

export interface MCPAccessSettings {
	tokenConfigured: boolean
	mcpConfigured: boolean
	accessToken?: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null
}

function isMCPAccessSettings(value: unknown): value is MCPAccessSettings {
	return (
		isRecord(value) &&
		typeof value.tokenConfigured === 'boolean' &&
		typeof value.mcpConfigured === 'boolean' &&
		(value.accessToken === undefined || typeof value.accessToken === 'string')
	)
}

export function getMCPAccessSettings(): Promise<MCPAccessSettings> {
	return getJson('/settings/mcp-access', isMCPAccessSettings)
}

export function rotateMCPAccessToken(): Promise<MCPAccessSettings> {
	return postJson('/settings/mcp-access/token', {}, isMCPAccessSettings)
}

export function revokeMCPAccessToken(): Promise<void> {
	return deleteResource('/settings/mcp-access/token')
}
