import { createBrowserRouter, Navigate } from 'react-router-dom'
import { ChatPage } from '../features/chat/pages/ChatPage'
import { RequireAuth } from '../features/auth/components/RequireAuth'
import { LoginPage } from '../features/auth/pages/LoginPage'
import { RegisterPage } from '../features/auth/pages/RegisterPage'
import { PostgresMcpPage } from '../features/chat/pages/PostgresMcpPage'
import { NotFoundPage } from '../pages/NotFoundPage'

export const router = createBrowserRouter([
  {
    path: '/',
    element: <Navigate to="/chat" replace />,
  },
  {
    path: '/chat',
    element: (
      <RequireAuth>
        <ChatPage />
      </RequireAuth>
    ),
  },
  {
    path: '/settings/mcp-connections',
    element: (
      <RequireAuth>
        <PostgresMcpPage />
      </RequireAuth>
    ),
  },
  {
    path: '/settings/postgres-mcp',
    element: <Navigate to="/settings/mcp-connections" replace />,
  },
  {
    path: '/login',
    element: <LoginPage />,
  },
  {
    path: '/register',
    element: <RegisterPage />,
  },
  {
    path: '*',
    element: <NotFoundPage />,
  },
])
