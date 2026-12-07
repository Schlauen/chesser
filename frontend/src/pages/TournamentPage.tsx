import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import {
  api, downloadUrl, fmtPts, fullName, RESULTS, resultLabel,
  type Member, type TournamentDetail, type TournamentPlayer,
} from '../api'
import { useAuth } from '../auth'
import { useAction, useApi } from '../hooks'
import { ErrorBox, StatusBadge } from '../components/ui'
import { TournamentForm } from './TournamentsPage'

type Tab = 'standings' | 'rounds' | 'players'

export default function TournamentPage() {
  const { id } = useParams()
  const [params] = useSearchParams()
  const { club, clubs } = useAuth()
  const navigate = useNavigate()
  const clubId = Number(params.get('club')) || club?.id
  const isAdmin = clubs.find((c) => c.id === clubId)?.role === 'admin'
  const base = `/clubs/${clubId}/tournaments/${id}`
  const { data, error, reload } = useApi<TournamentDetail>(clubId ? base : null)
  const action = useAction()
  const [tab, setTab] = useState<Tab>('standings')
  const [round, setRound] = useState(0)
  const [editing, setEditing] = useState(false)

  useEffect(() => {
    if (data) setRound((r) => (r === 0 || r > data.tournament.currentRound ? data.tournament.currentRound : r))
  }, [data])
  useEffect(() => {
    if (data && data.tournament.status === 'draft') setTab('players')
  }, [data?.tournament.status]) // eslint-disable-line react-hooks/exhaustive-deps

  const players = useMemo(() => new Map(data?.players.map((p) => [p.userId, p]) ?? []), [data])
  if (error) return <ErrorBox error={error} />
  if (!data) return <p className="muted">Loading…</p>
  const t = data.tournament

  const act = async (fn: () => Promise<unknown>, after?: () => void) => {
    if (await action.run(fn)) {
      await reload()
      after?.()
    }
  }
  const pairNext = () => act(() => api.post(`${base}/rounds`), () => { setTab('rounds'); setRound(t.currentRound + 1) })
  const undoRound = () => confirm(`Delete the pairings of round ${t.currentRound}?`) && act(() => api.del(`${base}/rounds/last`), () => setRound(t.currentRound - 1))
  const finish = () => confirm('Finish the tournament? Results are final.') && act(() => api.post(`${base}/finish`))
  const remove = async () => {
    if (confirm(`Delete "${t.name}" with all games? This cannot be undone.`) && (await action.run(() => api.del(base)))) navigate('/')
  }

  const roundGames = data.games.filter((g) => g.round === round)
  const roundComplete = data.games.filter((g) => g.round === t.currentRound).every((g) => g.result !== '')
  const name = (pid: number) => {
    const p = players.get(pid)
    return p ? fullName(p) : '?'
  }

  return (
    <div className="stack">
      <div className="page-header">
        <div>
          <h1>{t.name} <StatusBadge status={t.status} /></h1>
          <p className="muted">
            Swiss · {t.rounds} rounds{t.startDate && ` · ${t.startDate}`}{t.location && ` · ${t.location}`}
            {t.timeControl && ` · ${t.timeControl}`} · bye = {fmtPts(t.byePoints)} pt
          </p>
        </div>
        <a className="button" href={downloadUrl(`${base}/standings.csv`)}>Download standings</a>
      </div>

      {isAdmin && (
        <div className="card toolbar">
          {t.status !== 'finished' && t.currentRound < t.rounds && (
            <button className="primary" disabled={action.busy || !roundComplete} title={roundComplete ? '' : 'Enter all results first'} onClick={pairNext}>
              Pair round {t.currentRound + 1}
            </button>
          )}
          {t.status === 'running' && <button disabled={action.busy} onClick={undoRound}>Undo round {t.currentRound}</button>}
          {t.status === 'running' && <button disabled={action.busy || !roundComplete} onClick={finish}>Finish tournament</button>}
          {t.status !== 'finished' && <button onClick={() => setEditing(!editing)}>Edit details</button>}
          <button className="danger" disabled={action.busy} onClick={remove}>Delete</button>
          {!roundComplete && t.status === 'running' && <span className="muted">Enter all results of round {t.currentRound} to continue.</span>}
        </div>
      )}
      <ErrorBox error={action.error} />
      {editing && clubId && (
        <TournamentForm
          clubId={clubId}
          tournamentId={t.id}
          started={t.status !== 'draft'}
          initial={{ name: t.name, location: t.location, startDate: t.startDate ?? '', timeControl: t.timeControl, rounds: t.rounds, byePoints: t.byePoints }}
          onCancel={() => setEditing(false)}
          onSaved={() => { setEditing(false); reload() }}
        />
      )}

      <div className="tabs">
        {(['standings', 'rounds', 'players'] as Tab[]).map((x) => (
          <button key={x} className={tab === x ? 'active' : ''} onClick={() => setTab(x)}>
            {x === 'standings' ? 'Standings' : x === 'rounds' ? 'Pairings & results' : `Players (${data.players.length})`}
          </button>
        ))}
      </div>

      {tab === 'standings' && (
        <table className="card">
          <thead><tr><th>#</th><th>Name</th><th>Rating</th><th>Pts</th><th>Buchholz</th><th>SB</th><th>Wins</th></tr></thead>
          <tbody>
            {data.standings.map((s) => {
              const p = players.get(s.playerId)
              return (
                <tr key={s.playerId} className={p?.withdrawn ? 'muted' : ''}>
                  <td>{s.rank}</td>
                  <td>{name(s.playerId)}{p?.withdrawn && ' (withdrawn)'}</td>
                  <td>{p?.rating || ''}</td>
                  <td><b>{fmtPts(s.score)}</b></td>
                  <td>{fmtPts(s.buchholz)}</td>
                  <td>{s.sonnebornBerger}</td>
                  <td>{s.wins}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}

      {tab === 'rounds' && (
        t.currentRound === 0 ? <p className="muted">No round has been paired yet.</p> : (
          <div className="card">
            <div className="round-select">
              {Array.from({ length: t.currentRound }, (_, i) => i + 1).map((r) => (
                <button key={r} className={r === round ? 'active' : ''} onClick={() => setRound(r)}>Round {r}</button>
              ))}
            </div>
            <table>
              <thead><tr><th>Board</th><th>White</th><th className="center">Result</th><th>Black</th></tr></thead>
              <tbody>
                {roundGames.map((g) => (
                  <tr key={g.id}>
                    <td>{g.board}</td>
                    <td>{name(g.whiteId)}</td>
                    <td className="center">
                      {isAdmin && g.blackId !== 0 && t.status !== 'draft' ? (
                        <select
                          value={g.result}
                          className={g.result ? '' : 'pending'}
                          disabled={action.busy}
                          onChange={(e) => act(() => api.put(`${base}/games/${g.id}`, { result: e.target.value }))}
                        >
                          {RESULTS.map((r) => <option key={r.value} value={r.value}>{r.label}</option>)}
                        </select>
                      ) : (
                        resultLabel(g.result) || '–'
                      )}
                    </td>
                    <td>{g.blackId ? name(g.blackId) : <i className="muted">bye</i>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      )}

      {tab === 'players' && (
        <PlayersTab
          clubId={clubId!}
          base={base}
          players={data.players}
          editable={isAdmin && t.status !== 'finished'}
          started={t.status !== 'draft'}
          onChange={reload}
        />
      )}
    </div>
  )
}

function PlayersTab({ clubId, base, players, editable, started, onChange }: {
  clubId: number
  base: string
  players: TournamentPlayer[]
  editable: boolean
  started: boolean
  onChange: () => Promise<void>
}) {
  const members = useApi<Member[]>(editable ? `/clubs/${clubId}/members` : null)
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [filter, setFilter] = useState('')
  const action = useAction()
  const active = new Set(players.filter((p) => !p.withdrawn).map((p) => p.userId))
  const available = (members.data ?? [])
    .filter((m) => !active.has(m.id))
    .filter((m) => fullName(m).toLowerCase().includes(filter.toLowerCase()))

  const toggle = (id: number) => {
    const s = new Set(selected)
    if (s.has(id)) s.delete(id)
    else s.add(id)
    setSelected(s)
  }
  const add = async () => {
    if (await action.run(() => api.post(`${base}/players`, { userIds: [...selected] }))) {
      setSelected(new Set())
      await onChange()
    }
  }
  const removePlayer = async (p: TournamentPlayer) => {
    const msg = started ? `Withdraw ${fullName(p)} from the remaining rounds?` : `Remove ${fullName(p)}?`
    if (confirm(msg) && (await action.run(() => api.del(`${base}/players/${p.userId}`)))) await onChange()
  }

  return (
    <div className={editable ? 'two-col' : ''}>
      <div className="card">
        <h2>Participants</h2>
        <ErrorBox error={action.error} />
        {players.length === 0 && <p className="muted">No players yet.</p>}
        <table>
          <thead><tr><th>Name</th><th>Rating</th><th></th></tr></thead>
          <tbody>
            {players.map((p) => (
              <tr key={p.userId} className={p.withdrawn ? 'muted' : ''}>
                <td>{fullName(p)}{p.withdrawn && ' (withdrawn)'}</td>
                <td>{p.rating || ''}</td>
                <td className="right">
                  {editable && !p.withdrawn && <button className="small" onClick={() => removePlayer(p)}>{started ? 'Withdraw' : 'Remove'}</button>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editable && (
        <div className="card">
          <h2>Add club members</h2>
          {started && <p className="muted">Late entries start with 0 points from the next round.</p>}
          <input placeholder="Search…" value={filter} onChange={(e) => setFilter(e.target.value)} />
          <div className="checklist">
            {available.map((m) => (
              <label key={m.id} className="check">
                <input type="checkbox" checked={selected.has(m.id)} onChange={() => toggle(m.id)} />
                {fullName(m)} <span className="muted">{m.rating || ''}</span>
              </label>
            ))}
            {members.data && available.length === 0 && <p className="muted">All members are registered.</p>}
          </div>
          <div className="actions">
            <button className="primary" disabled={selected.size === 0 || action.busy} onClick={add}>Add {selected.size || ''} player{selected.size === 1 ? '' : 's'}</button>
            {available.length > 0 && <button onClick={() => setSelected(new Set(available.map((m) => m.id)))}>Select all</button>}
          </div>
        </div>
      )}
    </div>
  )
}
