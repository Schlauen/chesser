import { useEffect, useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, type User } from '../api'
import { useAuth } from '../auth'
import { useAction } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function ProfilePage() {
  const { user, clubs, refresh } = useAuth()
  const navigate = useNavigate()
  const [form, setForm] = useState<User | null>(user)
  const [saved, setSaved] = useState(false)
  const save = useAction()
  const pw = useAction()
  const del = useAction()
  const [pwForm, setPwForm] = useState({ currentPassword: '', newPassword: '' })
  const [pwDone, setPwDone] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState('')

  useEffect(() => setForm(user), [user])
  if (!form) return null

  const set = <K extends keyof User>(k: K, v: User[K]) => { setForm({ ...form, [k]: v }); setSaved(false) }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (await save.run(() => api.put('/me', form))) {
      await refresh()
      setSaved(true)
    }
  }

  const changePassword = async (e: FormEvent) => {
    e.preventDefault()
    setPwDone(false)
    if (await pw.run(() => api.put('/me/password', pwForm))) {
      setPwForm({ currentPassword: '', newPassword: '' })
      setPwDone(true)
    }
  }

  const deleteAccount = async () => {
    if (await del.run(() => api.del('/me'))) {
      await refresh()
      navigate('/login')
    }
  }

  return (
    <div className="stack">
      <h1>My profile</h1>
      {clubs.length === 0 && <div className="notice">You are not a member of any club yet. Ask your club admin for an invitation link.</div>}

      <form className="card" onSubmit={submit}>
        <h2>Personal data</h2>
        <ErrorBox error={save.error} />
        <div className="row">
          <Field label="First name"><input required value={form.firstName} onChange={(e) => set('firstName', e.target.value)} /></Field>
          <Field label="Last name"><input required value={form.lastName} onChange={(e) => set('lastName', e.target.value)} /></Field>
        </div>
        <div className="row">
          <Field label="Email"><input type="email" required value={form.email ?? ''} onChange={(e) => set('email', e.target.value)} /></Field>
          <Field label="Mobile phone" hint="Used for WhatsApp, e.g. +41 79 123 45 67"><input type="tel" value={form.phone} onChange={(e) => set('phone', e.target.value)} /></Field>
        </div>
        <div className="row">
          <Field label="FIDE ID"><input value={form.fideId} onChange={(e) => set('fideId', e.target.value)} /></Field>
          <Field label="Year of birth"><input type="number" min={1900} max={2100} value={form.birthYear ?? ''} onChange={(e) => set('birthYear', e.target.value ? Number(e.target.value) : null)} /></Field>
          <Field label="Rating" hint="Managed by your club"><input value={form.rating || '–'} disabled /></Field>
        </div>
        <label className="check"><input type="checkbox" checked={form.emailOptIn} onChange={(e) => set('emailOptIn', e.target.checked)} /> Receive club news by email</label>
        <label className="check"><input type="checkbox" checked={form.whatsappOptIn} onChange={(e) => set('whatsappOptIn', e.target.checked)} /> Receive club news by WhatsApp</label>
        <div className="actions">
          <button className="primary" disabled={save.busy}>Save</button>
          {saved && <span className="success">Saved ✓</span>}
        </div>
      </form>

      <form className="card" onSubmit={changePassword}>
        <h2>Change password</h2>
        <ErrorBox error={pw.error} />
        <div className="row">
          <Field label="Current password"><input type="password" autoComplete="current-password" required value={pwForm.currentPassword} onChange={(e) => setPwForm({ ...pwForm, currentPassword: e.target.value })} /></Field>
          <Field label="New password"><input type="password" autoComplete="new-password" minLength={8} required value={pwForm.newPassword} onChange={(e) => setPwForm({ ...pwForm, newPassword: e.target.value })} /></Field>
        </div>
        <div className="actions">
          <button disabled={pw.busy}>Change password</button>
          {pwDone && <span className="success">Password changed ✓</span>}
        </div>
      </form>

      <div className="card danger-zone">
        <h2>Delete account</h2>
        <p className="muted">Your personal data will be deleted. Games you played remain in tournament results as “Deleted member”.</p>
        <ErrorBox error={del.error} />
        <div className="row">
          <Field label='Type "DELETE" to confirm'><input value={confirmDelete} onChange={(e) => setConfirmDelete(e.target.value)} /></Field>
        </div>
        <button className="danger" disabled={confirmDelete !== 'DELETE' || del.busy} onClick={deleteAccount}>Delete my account</button>
      </div>
    </div>
  )
}
