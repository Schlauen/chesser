import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth'

export default function Layout() {
  const { user, clubs, club, selectClub, logout } = useAuth()
  const navigate = useNavigate()
  const isAdmin = club?.role === 'admin'

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">♞ Chesser</div>
        {clubs.length > 1 ? (
          <select className="club-select" value={club?.id} onChange={(e) => { selectClub(Number(e.target.value)); navigate('/') }}>
            {clubs.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        ) : (
          club && <span className="club-name">{club.name}</span>
        )}
        <nav>
          {club && <NavLink to="/" end>Tournaments</NavLink>}
          <NavLink to="/results">My results</NavLink>
          {isAdmin && <NavLink to="/members">Members</NavLink>}
          {isAdmin && <NavLink to="/messages">Messages</NavLink>}
          <NavLink to="/profile">{user?.firstName}</NavLink>
          <button className="link" onClick={async () => { await logout(); navigate('/login') }}>Log out</button>
        </nav>
      </header>
      <main className="content">
        <Outlet />
      </main>
    </div>
  )
}
