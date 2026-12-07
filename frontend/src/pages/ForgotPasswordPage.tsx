import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../api'
import { useAction } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function ForgotPasswordPage() {
  const [email, setEmail] = useState('')
  const [sent, setSent] = useState(false)
  const { busy, error, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (await run(() => api.post('/auth/forgot-password', { email }))) setSent(true)
  }

  return (
    <div className="auth-page">
      <form className="card narrow" onSubmit={submit}>
        <h1>Forgot password</h1>
        {sent ? (
          <>
            <p>If an account exists for <b>{email}</b>, we have sent an email with a link to reset your password.
              The link is valid for one hour.</p>
            <p className="muted">No email? Check your spam folder.</p>
          </>
        ) : (
          <>
            <p className="muted">Enter your email address and we will send you a link to choose a new password.</p>
            <ErrorBox error={error} />
            <Field label="Email"><input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} /></Field>
            <button className="primary" disabled={busy}>Send reset link</button>
          </>
        )}
        <p className="muted"><Link to="/login">Back to login</Link></p>
      </form>
    </div>
  )
}
