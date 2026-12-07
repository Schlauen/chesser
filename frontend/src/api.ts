// Typed client for the Chesser API.

export interface User {
  id: number
  email: string | null
  firstName: string
  lastName: string
  phone: string
  rating: number
  fideId: string
  birthYear: number | null
  emailOptIn: boolean
  whatsappOptIn: boolean
  hasAccount: boolean
}

export interface ClubRef {
  id: number
  name: string
  role: 'admin' | 'member'
}

export interface Member extends User {
  role: 'admin' | 'member'
  joinedAt: string
}

export interface Invite {
  id: number
  email: string | null
  memberId: number | null
  role: string
  maxUses: number
  uses: number
  expiresAt: string
  createdAt: string
}

export type TournamentStatus = 'draft' | 'running' | 'finished'

export interface Tournament {
  id: number
  clubId: number
  name: string
  location: string
  startDate: string | null
  timeControl: string
  system: 'swiss'
  rounds: number
  byePoints: number
  status: TournamentStatus
  currentRound: number
  playerCount: number
}

export interface TournamentPlayer {
  userId: number
  firstName: string
  lastName: string
  rating: number
  withdrawn: boolean
}

export interface Game {
  id: number
  round: number
  board: number
  whiteId: number
  blackId: number // 0 = bye
  result: string
}

export interface Standing {
  playerId: number
  rank: number
  score: number
  buchholz: number
  sonnebornBerger: number
  wins: number
  played: number
}

export interface TournamentDetail {
  tournament: Tournament
  players: TournamentPlayer[]
  games: Game[]
  standings: Standing[]
}

export interface MyGame {
  round: number
  color: 'white' | 'black' | ''
  opponentId?: number
  opponentName: string
  opponentRating: number
  result: string
  points: number
}

export interface MyTournament {
  id: number
  clubId: number
  clubName: string
  name: string
  startDate: string | null
  status: TournamentStatus
  rounds: number
  rank: number
  playerCount: number
  score: number
  games: MyGame[]
}

export interface Message {
  id: number
  channel: 'email' | 'whatsapp'
  subject: string
  body: string
  sentBy: string
  status: 'sending' | 'done'
  recipients: number
  delivered: number
  failed: number
  skipped: number
  createdAt: string
}

export interface ServerConfig {
  emailEnabled: boolean
  whatsappEnabled: boolean
  allowRegistration: boolean
}

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api${path}`, {
    method,
    credentials: 'same-origin',
    headers: {
      'X-Requested-With': 'chesser',
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const text = await res.text()
  const data = text ? JSON.parse(text) : null
  if (!res.ok) {
    throw new ApiError(res.status, data?.error ?? res.statusText)
  }
  return data as T
}

export const api = {
  get: <T>(path: string) => request<T>('GET', path),
  post: <T>(path: string, body: unknown = {}) => request<T>('POST', path, body),
  put: <T>(path: string, body: unknown) => request<T>('PUT', path, body),
  del: <T>(path: string) => request<T>('DELETE', path),
}

/** URL for file downloads (the browser sends the session cookie). */
export const downloadUrl = (path: string) => `/api${path}`

export const RESULTS: { value: string; label: string }[] = [
  { value: '', label: '–' },
  { value: '1-0', label: '1–0' },
  { value: '1/2-1/2', label: '½–½' },
  { value: '0-1', label: '0–1' },
  { value: '+-', label: '+/− (forfeit)' },
  { value: '-+', label: '−/+ (forfeit)' },
  { value: '0-0', label: '0–0 (double forfeit)' },
]

export const resultLabel = (r: string) =>
  r === 'bye' ? 'bye' : (RESULTS.find((x) => x.value === r)?.label ?? r)

export const fmtPts = (p: number) => {
  const whole = Math.floor(p)
  const half = p - whole >= 0.5
  if (!half) return String(whole)
  return whole === 0 ? '½' : `${whole}½`
}

export const fullName = (u: { firstName: string; lastName: string }) => `${u.firstName} ${u.lastName}`
