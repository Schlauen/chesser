import { useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, type Tournament } from '../api'
import { useAuth } from '../auth'
import { useAction, useApi } from '../hooks'
import { ErrorBox, Field, StatusBadge } from '../components/ui'

export default function TournamentsPage() {
  const { club } = useAuth()
  const { data, error } = useApi<Tournament[]>(club ? `/clubs/${club.id}/tournaments` : null)
  const [showForm, setShowForm] = useState(false)
  const isAdmin = club?.role === 'admin'

  if (!club) return null
  return (
    <div className="stack">
      <div className="page-header">
        <h1>Tournaments</h1>
        {isAdmin && !showForm && <button className="primary" onClick={() => setShowForm(true)}>New tournament</button>}
      </div>
      {showForm && <TournamentForm clubId={club.id} onCancel={() => setShowForm(false)} />}
      <ErrorBox error={error} />
      {data?.length === 0 && <p className="muted">No tournaments yet.</p>}
      {data && data.length > 0 && (
        <table className="card">
          <thead><tr><th>Name</th><th>Date</th><th>System</th><th>Rounds</th><th>Players</th><th>Status</th></tr></thead>
          <tbody>
            {data.map((t) => (
              <tr key={t.id}>
                <td><Link to={`/tournaments/${t.id}`}>{t.name}</Link></td>
                <td>{t.startDate ?? '–'}</td>
                <td>Swiss</td>
                <td>{t.currentRound} / {t.rounds}</td>
                <td>{t.playerCount}</td>
                <td><StatusBadge status={t.status} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}

export interface TournamentFormValues {
  name: string
  location: string
  startDate: string
  timeControl: string
  rounds: number
  byePoints: number
}

export function TournamentForm({ clubId, initial, tournamentId, started, onCancel, onSaved }: {
  clubId: number
  initial?: TournamentFormValues
  tournamentId?: number
  started?: boolean
  onCancel: () => void
  onSaved?: () => void
}) {
  const navigate = useNavigate()
  const [form, setForm] = useState<TournamentFormValues>(initial ?? { name: '', location: '', startDate: '', timeControl: '', rounds: 5, byePoints: 1 })
  const { busy, error, run } = useAction()
  const set = <K extends keyof TournamentFormValues>(k: K, v: TournamentFormValues[K]) => setForm({ ...form, [k]: v })

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const body = { ...form, startDate: form.startDate || null }
    if (tournamentId) {
      if (await run(() => api.put(`/clubs/${clubId}/tournaments/${tournamentId}`, body))) onSaved?.()
    } else {
      let id = 0
      if (await run(async () => { id = (await api.post<{ id: number }>(`/clubs/${clubId}/tournaments`, body)).id })) navigate(`/tournaments/${id}`)
    }
  }

  return (
    <form className="card" onSubmit={submit}>
      <h2>{tournamentId ? 'Edit tournament' : 'New Swiss tournament'}</h2>
      <ErrorBox error={error} />
      <div className="row">
        <Field label="Name"><input required value={form.name} onChange={(e) => set('name', e.target.value)} /></Field>
        <Field label="Start date"><input type="date" value={form.startDate} onChange={(e) => set('startDate', e.target.value)} /></Field>
      </div>
      <div className="row">
        <Field label="Location"><input value={form.location} onChange={(e) => set('location', e.target.value)} /></Field>
        <Field label="Time control"><input placeholder="e.g. 90'+30''" value={form.timeControl} onChange={(e) => set('timeControl', e.target.value)} /></Field>
      </div>
      <div className="row">
        <Field label="Rounds"><input type="number" min={1} max={30} required value={form.rounds} onChange={(e) => set('rounds', Number(e.target.value))} /></Field>
        <Field label="Points for a bye">
          <select value={form.byePoints} disabled={started} onChange={(e) => set('byePoints', Number(e.target.value))}>
            <option value={1}>1</option><option value={0.5}>½</option><option value={0}>0</option>
          </select>
        </Field>
      </div>
      <div className="actions">
        <button className="primary" disabled={busy}>{tournamentId ? 'Save' : 'Create'}</button>
        <button type="button" onClick={onCancel}>Cancel</button>
      </div>
    </form>
  )
}
