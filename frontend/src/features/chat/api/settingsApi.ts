import { getJson, putJson } from '../../../shared/api/apiClient'

export interface SystemPromptSettings {
	systemPrompt: string
	usesBasePrompt: boolean
	maxPromptLength: number
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null
}

function isSystemPromptSettings(value: unknown): value is SystemPromptSettings {
	return (
		isRecord(value) &&
		typeof value.systemPrompt === 'string' &&
		typeof value.usesBasePrompt === 'boolean' &&
		typeof value.maxPromptLength === 'number'
	)
}

export function getSystemPromptSettings(): Promise<SystemPromptSettings> {
	return getJson('/settings/system-prompt', isSystemPromptSettings)
}

export function updateSystemPromptSettings(
	systemPrompt: string,
): Promise<SystemPromptSettings> {
	return putJson(
		'/settings/system-prompt',
		{ systemPrompt },
		isSystemPromptSettings,
	)
}
