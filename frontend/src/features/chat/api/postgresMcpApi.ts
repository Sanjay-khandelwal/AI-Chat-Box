import { deleteResource, getJson, postJson, putJson } from '../../../shared/api/apiClient'

export interface PostgresMcpSettings {
	connected: boolean
	tokenConfigured: boolean
	mcpConfigured: boolean
	accessToken?: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null
}

function isPostgresMcpSettings(value: unknown): value is PostgresMcpSettings {
	return (
		isRecord(value) &&
		typeof value.connected === 'boolean' &&
		typeof value.tokenConfigured === 'boolean' &&
		typeof value.mcpConfigured === 'boolean' &&
		(value.accessToken === undefined || typeof value.accessToken === 'string')
	)
}

export function getPostgresMcpSettings(): Promise<PostgresMcpSettings> {
	return getJson('/settings/postgres-connection', isPostgresMcpSettings)
}

export function savePostgresMcpConnection(databaseUrl: string): Promise<PostgresMcpSettings> {
	return putJson(
		'/settings/postgres-connection',
		{ databaseUrl },
		isPostgresMcpSettings,
	)
}

export function rotatePostgresMcpToken(): Promise<PostgresMcpSettings> {
	return postJson('/settings/postgres-connection/token', {}, isPostgresMcpSettings)
}

export function deletePostgresMcpConnection(): Promise<void> {
	return deleteResource('/settings/postgres-connection')
}
