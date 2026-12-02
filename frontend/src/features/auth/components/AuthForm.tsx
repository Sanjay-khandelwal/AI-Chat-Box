import { useEffect, useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { ErrorNotice } from '../../../shared/components/ErrorNotice'
import { RobotAvatarIcon } from '../../chat/components/RobotAvatarIcon'
import { useChatStore } from '../../chat/store/chatStore'
import { useAuthStore } from '../store/authStore'

interface AuthFormProps {
  mode: 'login' | 'register'
}

export function AuthForm({ mode }: AuthFormProps) {
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const user = useAuthStore((state) => state.user)
  const status = useAuthStore((state) => state.status)
  const isBusy = useAuthStore((state) => state.isBusy)
  const error = useAuthStore((state) => state.error)
  const initialize = useAuthStore((state) => state.initialize)
  const login = useAuthStore((state) => state.login)
  const register = useAuthStore((state) => state.register)
  const dismissError = useAuthStore((state) => state.dismissError)
  const navigate = useNavigate()
  const isRegister = mode === 'register'

  useEffect(() => {
    void initialize()
  }, [initialize])

  if (status === 'authenticated' && user) {
    return <Navigate to="/chat" replace />
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const succeeded = isRegister
      ? await register(email, password)
      : await login(email, password)
    if (succeeded) {
      useChatStore.getState().reset()
      navigate('/chat', { replace: true })
    }
  }

  return (
    <main className="auth-shell">
      <section className="auth-card" aria-labelledby="auth-title">
        <Link className="brand auth-brand" to="/chat">
          <span className="brand-mark brand-mark-robot" aria-hidden="true">
            <RobotAvatarIcon />
          </span>
          <span>AI Chat Box</span>
        </Link>
        <h1 id="auth-title">{isRegister ? 'Create your account' : 'Welcome back'}</h1>
        <p className="auth-description">
          {isRegister ? 'Your conversations are separated from other accounts.' : 'Sign in to continue to your chats.'}
        </p>
        {error && <ErrorNotice message={error} onDismiss={dismissError} />}
        <form className="auth-form" onSubmit={(event) => void handleSubmit(event)}>
          <label htmlFor="auth-email">Email</label>
          <input
            id="auth-email"
            autoComplete="email"
            type="email"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            maxLength={254}
            required
          />
          <label htmlFor="auth-password">Password</label>
          <input
            id="auth-password"
            autoComplete={isRegister ? 'new-password' : 'current-password'}
            type="password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            minLength={8}
            maxLength={72}
            required
          />
          {isRegister && <p className="auth-hint">Use 8–72 characters. Passwords are stored as bcrypt hashes.</p>}
          <button type="submit"           disabled={isBusy || status === 'loading'}>
            {isBusy ? 'Please wait…' : isRegister ? 'Create account' : 'Sign in'}
          </button>
        </form>
        <p className="auth-switch">
          {isRegister ? 'Already have an account?' : 'New to AI Chat Box?'}{' '}
          <Link to={isRegister ? '/login' : '/register'}>
            {isRegister ? 'Sign in' : 'Create an account'}
          </Link>
        </p>
      </section>
    </main>
  )
}
