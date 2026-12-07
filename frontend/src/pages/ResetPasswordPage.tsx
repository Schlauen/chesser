import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { useAction } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function ResetPasswordPage() {
  const { token } = useParams()
  const { refresh } = useAuth()
  const navigate = useNavigate()
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const { busy, error, setError, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (password !== confirm) {
      setError('The passwords do not match')
      return
    }
    if (await run(() => api.post('/auth/reset-password', { token, password }))) {
      await refresh()
      navigate('/')
    }
  }

  return (
    <div className="auth-page">
      <form className="card narrow" onSubmit={submit}>
        <h1>Choose a new password</h1>
        <ErrorBox error={error} />
        <Field label="New password" hint="At least 8 characters">
          <input type="password" autoComplete="new-password" required minLength={8} value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Field label="Repeat new password">
          <input type="password" autoComplete="new-password" required minLength={8} value={confirm} onChange={(e) => setConfirm(e.target.value)} />
        </Field>
        <button className="primary" disabled={busy}>Set password and log in</button>
        <p className="muted"><Link to="/forgot-password">Request a new link</Link> · <Link to="/login">Back to login</Link></p>
      </form>
    </div>
  )
}
