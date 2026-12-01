import { Link } from 'react-router-dom'

export function NotFoundPage() {
  return (
    <main className="not-found">
      <p>404</p>
      <h1>Page not found</h1>
      <p>The page you requested does not exist.</p>
      <Link to="/chat">Return to chat</Link>
    </main>
  )
}
