import { create } from 'zustand'
import { ApiError, getErrorMessage } from '../../../shared/api/ApiError'
import * as authApi from '../api/authApi'
import type { AuthUser } from '../model/auth'

type AuthStatus = 'loading' | 'authenticated' | 'unauthenticated'

interface AuthState {
  user: AuthUser | null
  status: AuthStatus
  isBusy: boolean
  error: string | null
  initialize: () => Promise<void>
  login: (email: string, password: string) => Promise<boolean>
  register: (email: string, password: string) => Promise<boolean>
  logout: () => Promise<boolean>
  dismissError: () => void
}

export const useAuthStore = create<AuthState>()((set, get) => {
  let initialization: Promise<void> | null = null

  async function authenticate(
    action: (email: string, password: string) => Promise<AuthUser>,
    email: string,
    password: string,
  ): Promise<boolean> {
    set({ isBusy: true, error: null })
    try {
      const user = await action(email, password)
      set({ user, status: 'authenticated' })
      return true
    } catch (error) {
      set({ user: null, status: 'unauthenticated', error: getErrorMessage(error) })
      return false
    } finally {
      set({ isBusy: false })
    }
  }

  return {
    user: null,
    status: 'loading',
    isBusy: false,
    error: null,
    initialize: async () => {
      if (get().status !== 'loading') {
        return
      }
      if (initialization) {
        return initialization
      }
      initialization = (async () => {
        try {
          const user = await authApi.getCurrentUser()
          set({ user, status: 'authenticated', error: null })
        } catch (error) {
          set({
            user: null,
            status: 'unauthenticated',
            error: error instanceof ApiError && error.status === 401 ? null : getErrorMessage(error),
          })
        } finally {
          initialization = null
        }
      })()
      return initialization
    },
    login: (email, password) => authenticate(authApi.login, email, password),
    register: (email, password) => authenticate(authApi.register, email, password),
    logout: async () => {
      set({ isBusy: true, error: null })
      try {
        await authApi.logout()
        set({ user: null, status: 'unauthenticated' })
        return true
      } catch (error) {
        set({ error: getErrorMessage(error) })
        return false
      } finally {
        set({ isBusy: false })
      }
    },
    dismissError: () => set({ error: null }),
  }
})
