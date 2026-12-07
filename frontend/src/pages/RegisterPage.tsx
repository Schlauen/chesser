import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { useAction } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function RegisterPage() {
  const { refresh, selectClub } = useAuth()
  const navigate = useNavigate()
  const [form, setForm] = useState({ clubName: '', firstName: '', lastName: '', email: '', password: '' })
  const { busy, error, run } = useAction()
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => setForm({ ...form, [k]: e.target.value })

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    let clubId = 0
    if (await run(async () => { clubId = (await api.post<{ clubId: number }>('/auth/register', form)).clubId })) {
      selectClub(clubId)
      await refresh()
      navigate('/members')
    }
  }

  return (
    <div className="auth-page">
      <form className="card narrow" onSubmit={submit}>
        <h1>Register your club</h1>
        <p className="muted">You will be the club's first administrator.</p>
        <ErrorBox error={error} />
        <Field label="Club name"><input required value={form.clubName} onChange={set('clubName')} /></Field>
        <div className="row">
          <Field label="First name"><input required value={form.firstName} onChange={set('firstName')} /></Field>
          <Field label="Last name"><input required value={form.lastName} onChange={set('lastName')} /></Field>
        </div>
        <Field label="Email"><input type="email" required value={form.email} onChange={set('email')} /></Field>
        <Field label="Password" hint="At least 8 characters"><input type="password" autoComplete="new-password" required minLength={8} value={form.password} onChange={set('password')} /></Field>
        <button className="primary" disabled={busy}>Create club</button>
        <p className="muted">Already registered? <Link to="/login">Log in</Link></p>
      </form>
    </div>
  )
}
