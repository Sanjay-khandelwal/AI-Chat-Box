import {
	deleteResource,
	getJson,
	postJson,
	putJson,
} from '../../../shared/api/apiClient'

export interface GoogleSheetsSettings {
	mcpConfigured: boolean
	configured: boolean
	connected: boolean
	serviceAccountEmail?: string
	spreadsheetId?: string
	spreadsheetName?: string
}

export interface GoogleSpreadsheet {
	id: string
	name: string
}

export interface GoogleSpreadsheetPage {
	spreadsheets: GoogleSpreadsheet[]
	nextPageToken?: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null
}

function isGoogleSheetsSettings(value: unknown): value is GoogleSheetsSettings {
	return (
		isRecord(value) &&
		typeof value.mcpConfigured === 'boolean' &&
		typeof value.configured === 'boolean' &&
		typeof value.connected === 'boolean' &&
		(value.serviceAccountEmail === undefined || typeof value.serviceAccountEmail === 'string') &&
		(value.spreadsheetId === undefined || typeof value.spreadsheetId === 'string') &&
		(value.spreadsheetName === undefined || typeof value.spreadsheetName === 'string')
	)
}

function isGoogleSpreadsheetPage(value: unknown): value is GoogleSpreadsheetPage {
	return (
		isRecord(value) &&
		Array.isArray(value.spreadsheets) &&
		value.spreadsheets.every(
			(spreadsheet) =>
				isRecord(spreadsheet) &&
				typeof spreadsheet.id === 'string' &&
				typeof spreadsheet.name === 'string',
		) &&
		(value.nextPageToken === undefined || typeof value.nextPageToken === 'string')
	)
}

export function getGoogleSheetsSettings(): Promise<GoogleSheetsSettings> {
	return getJson('/settings/google-sheets', isGoogleSheetsSettings)
}

export function connectGoogleSheets(credentialsJson: string): Promise<GoogleSheetsSettings> {
	return postJson(
		'/settings/google-sheets',
		{ credentialsJson },
		isGoogleSheetsSettings,
	)
}

export function listGoogleSpreadsheets(pageToken?: string): Promise<GoogleSpreadsheetPage> {
	const query = pageToken ? `?pageToken=${encodeURIComponent(pageToken)}` : ''
	return getJson(`/settings/google-sheets/spreadsheets${query}`, isGoogleSpreadsheetPage)
}

export function selectGoogleSpreadsheet(spreadsheetId: string): Promise<GoogleSheetsSettings> {
	return putJson(
		'/settings/google-sheets/spreadsheet',
		{ spreadsheetId },
		isGoogleSheetsSettings,
	)
}

export function disconnectGoogleSheets(): Promise<void> {
	return deleteResource('/settings/google-sheets')
}
