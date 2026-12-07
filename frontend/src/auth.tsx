import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react'
import { api, ApiError, type ClubRef, type ServerConfig, type User } from './api'

interface AuthState {
  user: User | null
  clubs: ClubRef[]
  club: ClubRef | null
  config: ServerConfig | null
  loading: boolean
  refresh: () => Promise<void>
  selectClub: (id: number) => void
  logout: () => Promise<void>
}

const AuthContext = createContext<AuthState | null>(null)
const CLUB_KEY = 'chesser.club'

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [clubs, setClubs] = useState<ClubRef[]>([])
  const [clubId, setClubId] = useState<number | null>(() => Number(localStorage.getItem(CLUB_KEY)) || null)
  const [config, setConfig] = useState<ServerConfig | null>(null)
  const [loading, setLoading] = useState(true)

  const refresh = useCallback(async () => {
    try {
      const me = await api.get<{ user: User; clubs: ClubRef[] }>('/me')
      setUser(me.user)
      setClubs(me.clubs)
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 401)) console.error(e)
      setUser(null)
      setClubs([])
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    refresh()
    api.get<ServerConfig>('/config').then(setConfig).catch(console.error)
  }, [refresh])

  const selectClub = (id: number) => {
    localStorage.setItem(CLUB_KEY, String(id))
    setClubId(id)
  }

  const logout = async () => {
    await api.post('/auth/logout')
    setUser(null)
    setClubs([])
  }

  const club = clubs.find((c) => c.id === clubId) ?? clubs[0] ?? null

  return (
    <AuthContext.Provider value={{ user, clubs, club, config, loading, refresh, selectClub, logout }}>
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth outside AuthProvider')
  return ctx
}
