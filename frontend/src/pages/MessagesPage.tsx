import { useEffect, useState, type FormEvent } from 'react'
import { api, fullName, type Member, type Message } from '../api'
import { useAuth } from '../auth'
import { useAction, useApi } from '../hooks'
import { ErrorBox, Field } from '../components/ui'

export default function MessagesPage() {
  const { club, config } = useAuth()
  const clubId = club!.id
  const members = useApi<Member[]>(`/clubs/${clubId}/members`)
  const history = useApi<Message[]>(`/clubs/${clubId}/messages`)
  const [channel, setChannel] = useState<'email' | 'whatsapp'>('email')
  const [subject, setSubject] = useState('')
  const [body, setBody] = useState('')
  const [everyone, setEveryone] = useState(true)
  const [selected, setSelected] = useState<Set<number>>(new Set())
  const [sentInfo, setSentInfo] = useState(false)
  const { busy, error, run } = useAction()

  // Refresh while messages are being delivered.
  const sending = history.data?.some((m) => m.status === 'sending')
  useEffect(() => {
    if (!sending) return
    const t = setInterval(history.reload, 3000)
    return () => clearInterval(t)
  }, [sending, history.reload])

  const reachable = (m: Member) => channel === 'email' ? !!m.email && m.emailOptIn : !!m.phone && m.whatsappOptIn
  const recipients = (members.data ?? []).filter((m) => everyone || selected.has(m.id))
  const reachableCount = recipients.filter(reachable).length

  const toggle = (id: number) => {
    const s = new Set(selected)
    if (s.has(id)) s.delete(id)
    else s.add(id)
    setSelected(s)
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!confirm(`Send this ${channel === 'email' ? 'email' : 'WhatsApp message'} to ${reachableCount} member(s)?`)) return
    const ok = await run(() => api.post(`/clubs/${clubId}/messages`, {
      channel, subject, body, recipientIds: everyone ? [] : [...selected],
    }))
    if (ok) {
      setSubject('')
      setBody('')
      setSentInfo(true)
      history.reload()
    }
  }

  return (
    <div className="stack">
      <h1>Messages</h1>
      <form className="card" onSubmit={submit}>
        <h2>New message</h2>
        <ErrorBox error={error} />
        {sentInfo && <div className="success">Message is being sent. See the delivery status below.</div>}
        {!config?.emailEnabled && channel === 'email' && (
          <div className="notice">SMTP is not configured on the server: emails are only written to the server log.</div>
        )}
        <div className="row">
          <Field label="Channel">
            <select value={channel} onChange={(e) => setChannel(e.target.value as 'email' | 'whatsapp')}>
              <option value="email">Email</option>
              <option value="whatsapp" disabled={!config?.whatsappEnabled}>WhatsApp{config?.whatsappEnabled ? '' : ' (not configured)'}</option>
            </select>
          </Field>
          <Field label="Recipients">
            <select value={everyone ? 'all' : 'selected'} onChange={(e) => setEveryone(e.target.value === 'all')}>
              <option value="all">All members</option>
              <option value="selected">Selected members</option>
            </select>
          </Field>
        </div>
        {!everyone && (
          <div className="checklist">
            {members.data?.map((m) => (
              <label key={m.id} className="check">
                <input type="checkbox" checked={selected.has(m.id)} onChange={() => toggle(m.id)} />
                {fullName(m)} {!reachable(m) && <span className="muted">(not reachable via {channel})</span>}
              </label>
            ))}
          </div>
        )}
        {channel === 'email' && (
          <Field label="Subject"><input required value={subject} onChange={(e) => setSubject(e.target.value)} /></Field>
        )}
        <Field label="Message" hint={channel === 'whatsapp' ? 'Sent via your approved WhatsApp template; line breaks are removed. Max. 1000 characters.' : undefined}>
          <textarea rows={8} required maxLength={channel === 'whatsapp' ? 1000 : undefined} value={body} onChange={(e) => setBody(e.target.value)} />
        </Field>
        <div className="actions">
          <button className="primary" disabled={busy || reachableCount === 0}>Send to {reachableCount} member{reachableCount === 1 ? '' : 's'}</button>
          {recipients.length > reachableCount && (
            <span className="muted">{recipients.length - reachableCount} without {channel === 'email' ? 'email address' : 'phone number'} or consent will be skipped</span>
          )}
        </div>
      </form>

      <div className="card">
        <h2>Sent messages</h2>
        {history.data?.length === 0 && <p className="muted">No messages sent yet.</p>}
        <table>
          <thead><tr><th>Date</th><th>Channel</th><th>Subject / text</th><th>By</th><th>Delivered</th></tr></thead>
          <tbody>
            {history.data?.map((m) => (
              <tr key={m.id}>
                <td className="nowrap">{new Date(m.createdAt).toLocaleString()}</td>
                <td>{m.channel === 'email' ? 'Email' : 'WhatsApp'}</td>
                <td><b>{m.subject}</b> <span className="muted">{m.body.slice(0, 80)}{m.body.length > 80 ? '…' : ''}</span></td>
                <td>{m.sentBy}</td>
                <td className="nowrap">
                  {m.status === 'sending' ? 'sending…' : `${m.delivered} / ${m.recipients}`}
                  {m.failed > 0 && <span className="error-text"> · {m.failed} failed</span>}
                  {m.skipped > 0 && <span className="muted"> · {m.skipped} skipped</span>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  )
}
