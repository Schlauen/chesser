import { Navigate, Route, Routes } from 'react-router-dom'
import { useAuth } from './auth'
import Layout from './components/Layout'
import LoginPage from './pages/LoginPage'
import RegisterPage from './pages/RegisterPage'
import InvitePage from './pages/InvitePage'
import ForgotPasswordPage from './pages/ForgotPasswordPage'
import ResetPasswordPage from './pages/ResetPasswordPage'
import ProfilePage from './pages/ProfilePage'
import MyResultsPage from './pages/MyResultsPage'
import TournamentsPage from './pages/TournamentsPage'
import TournamentPage from './pages/TournamentPage'
import MembersPage from './pages/MembersPage'
import MessagesPage from './pages/MessagesPage'
import type { ReactNode } from 'react'

function RequireAuth({ children, admin }: { children: ReactNode; admin?: boolean }) {
  const { user, club, loading } = useAuth()
  if (loading) return <p className="muted center">Loading…</p>
  if (!user) return <Navigate to="/login" replace />
  if (admin && club?.role !== 'admin') return <Navigate to="/" replace />
  return <>{children}</>
}

export default function App() {
  const { user, club, loading } = useAuth()
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route path="/register" element={<RegisterPage />} />
      <Route path="/invite/:token" element={<InvitePage />} />
      <Route path="/forgot-password" element={<ForgotPasswordPage />} />
      <Route path="/reset-password/:token" element={<ResetPasswordPage />} />
      <Route element={<RequireAuth><Layout /></RequireAuth>}>
        <Route index element={loading ? null : user && !club ? <Navigate to="/profile" /> : <TournamentsPage />} />
        <Route path="tournaments/:id" element={<TournamentPage />} />
        <Route path="results" element={<MyResultsPage />} />
        <Route path="profile" element={<ProfilePage />} />
        <Route path="members" element={<RequireAuth admin><MembersPage /></RequireAuth>} />
        <Route path="messages" element={<RequireAuth admin><MessagesPage /></RequireAuth>} />
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}
