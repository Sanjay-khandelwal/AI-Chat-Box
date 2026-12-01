import { getJson, postJson, postResource } from '../../../shared/api/apiClient'
import type { AuthResponse, AuthUser } from '../model/auth'

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isAuthResponse(value: unknown): value is AuthResponse {
  return (
    isRecord(value) &&
    isRecord(value.user) &&
    typeof value.user.id === 'string' &&
    typeof value.user.email === 'string' &&
    typeof value.user.createdAt === 'string'
  )
}

export async function getCurrentUser(): Promise<AuthUser> {
  const response = await getJson('/auth/me', isAuthResponse)
  return response.user
}

export async function register(email: string, password: string): Promise<AuthUser> {
  const response = await postJson('/auth/register', { email, password }, isAuthResponse)
  return response.user
}

export async function login(email: string, password: string): Promise<AuthUser> {
  const response = await postJson('/auth/login', { email, password }, isAuthResponse)
  return response.user
}

export function logout(): Promise<void> {
  return postResource('/auth/logout')
}
