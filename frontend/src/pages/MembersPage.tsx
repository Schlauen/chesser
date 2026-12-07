import { useState, type FormEvent } from 'react'
import { api, fullName, type Invite, type Member } from '../api'
import { useAuth } from '../auth'
import { useAction, useApi } from '../hooks'
import { CopyLink, ErrorBox, Field } from '../components/ui'

type MemberForm = {
  firstName: string
  lastName: string
  email: string
  phone: string
  rating: number
  fideId: string
  birthYear: number | null
  role: 'admin' | 'member'
  emailOptIn: boolean
  whatsappOptIn: boolean
}

const emptyForm: MemberForm = {
  firstName: '', lastName: '', email: '', phone: '', rating: 0, fideId: '', birthYear: null,
  role: 'member', emailOptIn: true, whatsappOptIn: false,
}

export default function MembersPage() {
  const { club, user, refresh } = useAuth()
  const clubId = club!.id
  const members = useApi<Member[]>(`/clubs/${clubId}/members`)
  const invites = useApi<Invite[]>(`/clubs/${clubId}/invites`)
  const [mode, setMode] = useState<'none' | 'create' | 'invite'>('none')
  const [editing, setEditing] = useState<Member | null>(null)
  const [link, setLink] = useState<string | null>(null)
  const action = useAction()
  const [filter, setFilter] = useState('')

  const reloadAll = async () => { await Promise.all([members.reload(), invites.reload()]) }

  const shareLink = async () => {
    let url = ''
    if (await action.run(async () => { url = (await api.post<{ inviteLink: string }>(`/clubs/${clubId}/invites`, { maxUses: 0, expiresInDays: 30 })).inviteLink })) {
      setLink(url)
      invites.reload()
    }
  }
  const sendInvite = async (m: Member) => {
    let url = ''
    if (await action.run(async () => { url = (await api.post<{ inviteLink: string }>(`/clubs/${clubId}/members/${m.id}/invite`)).inviteLink })) {
      setLink(url)
      invites.reload()
    }
  }
  const removeMember = async (m: Member) => {
    if (!confirm(`Remove ${fullName(m)} from the club?`)) return
    if (await action.run(() => api.del(`/clubs/${clubId}/members/${m.id}`))) {
      if (m.id === user?.id) await refresh()
      reloadAll()
    }
  }
  const revoke = async (i: Invite) => {
    if (await action.run(() => api.del(`/clubs/${clubId}/invites/${i.id}`))) invites.reload()
  }

  const list = (members.data ?? []).filter((m) =>
    `${fullName(m)} ${m.email ?? ''}`.toLowerCase().includes(filter.toLowerCase()))

  return (
    <div className="stack">
      <div className="page-header">
        <h1>Members <span className="muted">({members.data?.length ?? 0})</span></h1>
        <div className="actions">
          <button className="primary" onClick={() => { setMode('create'); setEditing(null) }}>Add member</button>
          <button onClick={() => { setMode('invite'); setEditing(null) }}>Invite by email</button>
          <button onClick={shareLink} disabled={action.busy}>Create invite link</button>
        </div>
      </div>
      <ErrorBox error={action.error ?? members.error} />
      {link && (
        <div className="notice">
          <p>Share this invitation link (e.g. in your club's WhatsApp group). Anyone with the link can join.</p>
          <CopyLink url={link} />
          <button className="link" onClick={() => setLink(null)}>Close</button>
        </div>
      )}
      {mode === 'create' && <MemberEditor clubId={clubId} onDone={() => { setMode('none'); reloadAll() }} />}
      {mode === 'invite' && <EmailInvite clubId={clubId} onDone={() => { setMode('none'); invites.reload() }} />}
      {editing && <MemberEditor clubId={clubId} member={editing} onDone={() => { setEditing(null); reloadAll() }} />}

      <div className="card">
        <input placeholder="Search members…" value={filter} onChange={(e) => setFilter(e.target.value)} />
        <table>
          <thead><tr><th>Name</th><th>Email</th><th>Phone</th><th>Rating</th><th>Role</th><th>Account</th><th></th></tr></thead>
          <tbody>
            {list.map((m) => (
              <tr key={m.id}>
                <td>{fullName(m)}</td>
                <td>{m.email ?? <span className="muted">–</span>}</td>
                <td>{m.phone}{m.whatsappOptIn && m.phone && <span title="WhatsApp opt-in"> 💬</span>}</td>
                <td>{m.rating || ''}</td>
                <td>{m.role === 'admin' ? <b>admin</b> : 'member'}</td>
                <td>{m.hasAccount ? '✓' : <span className="muted">not yet</span>}</td>
                <td className="right nowrap">
                  {!m.hasAccount && m.email && <button className="small" disabled={action.busy} onClick={() => sendInvite(m)}>Send invite</button>}
                  <button className="small" onClick={() => { setEditing(m); setMode('none') }}>Edit</button>
                  <button className="small danger" onClick={() => removeMember(m)}>Remove</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {invites.data && invites.data.length > 0 && (
        <div className="card">
          <h2>Open invitations</h2>
          <table>
            <thead><tr><th>For</th><th>Role</th><th>Used</th><th>Expires</th><th></th></tr></thead>
            <tbody>
              {invites.data.map((i) => (
                <tr key={i.id}>
                  <td>{i.email ?? <i>shareable link</i>}</td>
                  <td>{i.role}</td>
                  <td>{i.uses}{i.maxUses ? ` / ${i.maxUses}` : ''}</td>
                  <td>{new Date(i.expiresAt).toLocaleDateString()}</td>
                  <td className="right"><button className="small" onClick={() => revoke(i)}>Revoke</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function MemberEditor({ clubId, member, onDone }: { clubId: number; member?: Member; onDone: () => void }) {
  const [form, setForm] = useState<MemberForm>(member ? {
    firstName: member.firstName, lastName: member.lastName, email: member.email ?? '', phone: member.phone,
    rating: member.rating, fideId: member.fideId, birthYear: member.birthYear, role: member.role,
    emailOptIn: member.emailOptIn, whatsappOptIn: member.whatsappOptIn,
  } : emptyForm)
  const [sendInvite, setSendInvite] = useState(true)
  const { busy, error, run } = useAction()
  const locked = !!member?.hasAccount // members manage their own personal data
  const set = <K extends keyof MemberForm>(k: K, v: MemberForm[K]) => setForm({ ...form, [k]: v })

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const body = { ...form, email: form.email || null }
    const ok = member
      ? await run(() => api.put(`/clubs/${clubId}/members/${member.id}`, body))
      : await run(() => api.post(`/clubs/${clubId}/members`, { ...body, sendInvite: sendInvite && !!form.email }))
    if (ok) onDone()
  }

  return (
    <form className="card" onSubmit={submit}>
      <h2>{member ? `Edit ${fullName(member)}` : 'Add member'}</h2>
      {locked && <p className="muted">This member manages their own personal data. You can change the role and rating.</p>}
      <ErrorBox error={error} />
      <div className="row">
        <Field label="First name"><input required disabled={locked} value={form.firstName} onChange={(e) => set('firstName', e.target.value)} /></Field>
        <Field label="Last name"><input required disabled={locked} value={form.lastName} onChange={(e) => set('lastName', e.target.value)} /></Field>
      </div>
      <div className="row">
        <Field label="Email"><input type="email" disabled={locked} value={form.email} onChange={(e) => set('email', e.target.value)} /></Field>
        <Field label="Mobile phone"><input type="tel" disabled={locked} value={form.phone} onChange={(e) => set('phone', e.target.value)} /></Field>
      </div>
      <div className="row">
        <Field label="Rating"><input type="number" min={0} max={3500} value={form.rating} onChange={(e) => set('rating', Number(e.target.value))} /></Field>
        <Field label="FIDE ID"><input disabled={locked} value={form.fideId} onChange={(e) => set('fideId', e.target.value)} /></Field>
        <Field label="Year of birth"><input type="number" disabled={locked} value={form.birthYear ?? ''} onChange={(e) => set('birthYear', e.target.value ? Number(e.target.value) : null)} /></Field>
        <Field label="Role">
          <select value={form.role} onChange={(e) => set('role', e.target.value as MemberForm['role'])}>
            <option value="member">Member</option><option value="admin">Admin</option>
          </select>
        </Field>
      </div>
      {!locked && (
        <>
          <label className="check"><input type="checkbox" checked={form.emailOptIn} onChange={(e) => set('emailOptIn', e.target.checked)} /> Agrees to club emails</label>
          <label className="check"><input type="checkbox" checked={form.whatsappOptIn} onChange={(e) => set('whatsappOptIn', e.target.checked)} /> Agrees to WhatsApp messages</label>
        </>
      )}
      {!member && (
        <label className="check"><input type="checkbox" checked={sendInvite} disabled={!form.email} onChange={(e) => setSendInvite(e.target.checked)} /> Send an invitation email so the member can log in</label>
      )}
      <div className="actions">
        <button className="primary" disabled={busy}>Save</button>
        <button type="button" onClick={onDone}>Cancel</button>
      </div>
    </form>
  )
}

function EmailInvite({ clubId, onDone }: { clubId: number; onDone: () => void }) {
  const [emails, setEmails] = useState('')
  const [role, setRole] = useState('member')
  const [sent, setSent] = useState<string[]>([])
  const { busy, error, run } = useAction()

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const list = emails.split(/[\s,;]+/).map((x) => x.trim()).filter(Boolean)
    const done: string[] = []
    await run(async () => {
      for (const email of list) {
        await api.post(`/clubs/${clubId}/invites`, { email, role })
        done.push(email)
      }
    })
    setSent(done)
    setEmails(list.filter((x) => !done.includes(x)).join('\n'))
  }

  return (
    <form className="card" onSubmit={submit}>
      <h2>Invite by email</h2>
      <ErrorBox error={error} />
      {sent.length > 0 && <div className="success">Invitations sent to {sent.join(', ')}</div>}
      <Field label="Email addresses" hint="One per line, or separated by commas">
        <textarea rows={4} required value={emails} onChange={(e) => setEmails(e.target.value)} />
      </Field>
      <div className="row">
        <Field label="Role">
          <select value={role} onChange={(e) => setRole(e.target.value)}>
            <option value="member">Member</option><option value="admin">Admin</option>
          </select>
        </Field>
      </div>
      <div className="actions">
        <button className="primary" disabled={busy}>Send invitations</button>
        <button type="button" onClick={onDone}>Close</button>
      </div>
    </form>
  )
}
