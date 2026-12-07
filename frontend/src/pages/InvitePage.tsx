import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../auth'
import { useAction, useApi } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

interface InviteInfo {
  clubName: string
  email: string | null
  role: string
  firstName?: string
  lastName?: string
}

export default function InvitePage() {
  const { token } = useParams()
  const { user, refresh, selectClub, loading } = useAuth()
  const navigate = useNavigate()
  const info = useApi<InviteInfo>(`/invites/${token}`)
  const [form, setForm] = useState({ firstName: '', lastName: '', email: '', password: '' })
  const { busy, error, run } = useAction()

  useEffect(() => {
    if (info.data) {
      setForm((f) => ({ ...f, firstName: info.data!.firstName ?? '', lastName: info.data!.lastName ?? '', email: info.data!.email ?? '' }))
    }
  }, [info.data])

  const accept = async (e?: FormEvent) => {
    e?.preventDefault()
    let clubId = 0
    if (await run(async () => { clubId = (await api.post<{ clubId: number }>(`/invites/${token}/accept`, form)).clubId })) {
      selectClub(clubId)
      await refresh()
      navigate('/')
    }
  }
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => setForm({ ...form, [k]: e.target.value })

  if (loading || info.loading) return <p className="muted center">Loading…</p>
  if (info.error) {
    return (
      <div className="auth-page"><div className="card narrow">
        <h1>Invitation</h1><ErrorBox error={info.error} /><Link to="/login">Go to login</Link>
      </div></div>
    )
  }

  return (
    <div className="auth-page">
      <div className="card narrow">
        <h1>Join {info.data?.clubName}</h1>
        <ErrorBox error={error} />
        {user ? (
          <>
            <p>You are logged in as <b>{user.email}</b>. Join the club with this account?</p>
            <button className="primary" disabled={busy} onClick={() => accept()}>Join {info.data?.clubName}</button>
          </>
        ) : (
          <form onSubmit={accept}>
            <p className="muted">Create your account to join. Already have one? <Link to="/login">Log in</Link> first, then open this link again.</p>
            <div className="row">
              <Field label="First name"><input required value={form.firstName} onChange={set('firstName')} /></Field>
              <Field label="Last name"><input required value={form.lastName} onChange={set('lastName')} /></Field>
            </div>
            <Field label="Email"><input type="email" required disabled={!!info.data?.email} value={form.email} onChange={set('email')} /></Field>
            <Field label="Password" hint="At least 8 characters"><input type="password" autoComplete="new-password" required minLength={8} value={form.password} onChange={set('password')} /></Field>
            <button className="primary" disabled={busy}>Create account and join</button>
          </form>
        )}
      </div>
    </div>
  )
}
