import { useState, type FormEvent } from 'react'
import { Link, Navigate, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { useAction } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function LoginPage() {
  const { user, refresh, config } = useAuth()
  const navigate = useNavigate()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const { busy, error, run } = useAction()

  if (user) return <Navigate to="/" replace />

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (await run(() => api.post('/auth/login', { email, password }))) {
      await refresh()
      navigate('/')
    }
  }

  return (
    <div className="auth-page">
      <form className="card narrow" onSubmit={submit}>
        <h1>♞ Chesser</h1>
        <p className="muted">Log in to your chess club.</p>
        <ErrorBox error={error} />
        <Field label="Email"><input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} /></Field>
        <Field label="Password"><input type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} /></Field>
        <button className="primary" disabled={busy}>Log in</button>
        <p className="muted"><Link to="/forgot-password">Forgot your password?</Link></p>
        {config?.allowRegistration && <p className="muted">New club? <Link to="/register">Register your club</Link></p>}
      </form>
    </div>
  )
}
