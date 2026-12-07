import { Link } from 'react-router-dom'
import { downloadUrl, fmtPts, resultLabel, type MyTournament } from '../api'
import { useApi } from '../hooks'
import { ErrorBox, StatusBadge } from '../components/ui'

export default function MyResultsPage() {
  const { data, error, loading } = useApi<MyTournament[]>('/me/results')

  return (
    <div className="stack">
      <div className="page-header">
        <h1>My results</h1>
        {data && data.length > 0 && <a className="button" href={downloadUrl('/me/results.csv')}>Download CSV</a>}
      </div>
      <ErrorBox error={error} />
      {loading && <p className="muted">Loading…</p>}
      {data?.length === 0 && <p className="muted">You have not played in any tournament yet.</p>}
      {data?.map((t) => (
        <section className="card" key={t.id}>
          <div className="page-header">
            <div>
              <h2><Link to={`/tournaments/${t.id}?club=${t.clubId}`}>{t.name}</Link></h2>
              <p className="muted">{t.clubName}{t.startDate && ` · ${t.startDate}`}</p>
            </div>
            <div className="summary">
              <StatusBadge status={t.status} />
              <div><b>{fmtPts(t.score)}</b> pts</div>
              <div>Rank <b>{t.rank}</b> / {t.playerCount}</div>
            </div>
          </div>
          <table>
            <thead><tr><th>Round</th><th>Colour</th><th>Opponent</th><th>Rating</th><th>Result</th><th>Points</th></tr></thead>
            <tbody>
              {t.games.map((g) => (
                <tr key={g.round}>
                  <td>{g.round}</td>
                  <td>{g.color && <span className={`piece ${g.color}`} title={g.color} />}</td>
                  <td>{g.opponentName}</td>
                  <td>{g.opponentRating || ''}</td>
                  <td>{resultLabel(g.result)}</td>
                  <td>{g.result ? fmtPts(g.points) : ''}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ))}
    </div>
  )
}
