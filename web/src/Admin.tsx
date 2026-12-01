import { useEffect, useState } from 'react'
import './admin.css'
import { api, Channel, SearchResult, Status, Video } from './api'

const watch = (id: string) => 'https://www.youtube.com/watch?v=' + id
const dur = (s: number) => (s >= 3600 ? Math.floor(s / 3600) + ':' : '') + String(Math.floor((s % 3600) / 60)).padStart(s >= 3600 ? 2 : 1, '0') + ':' + String(s % 60).padStart(2, '0')

function ChannelCard({ c, onChange }: { c: Channel; onChange: () => void }) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState(c.name)
  const [vids, setVids] = useState<Video[]>([])
  const [err, setErr] = useState('')

  const load = () => api<Video[]>('GET', `/api/channels/${c.id}/videos`).then(setVids).catch((e) => setErr(e.message))
  useEffect(() => { if (open) load() }, [open, c.count])
  useEffect(() => setName(c.name), [c.name])

  const run = (p: Promise<unknown>) => p.then(() => { setErr(''); onChange() }).catch((e) => setErr(e.message))

  return (
    <div className="chan">
      <div className="chead">
        {c.icon ? <img src={`/thumbs/${c.icon}.jpg`} alt="" /> : <div className="noicon" />}
        <input
          className="name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => name.trim() && name !== c.name && run(api('PATCH', `/api/channels/${c.id}`, { name: name.trim() }))}
        />
        <button onClick={() => setOpen(!open)}>{c.count} videos {open ? '▴' : '▾'}</button>
        <button className="danger" onClick={() => confirm(`Delete "${c.name}"?`) && run(api('DELETE', `/api/channels/${c.id}`))}>Delete</button>
      </div>
      {err && <div className="err" style={{ padding: '0 10px' }}>{err}</div>}
      {open && (
        <div className="vgrid">
          {vids.map((v) => (
            <div className="vcell" key={v.id}>
              <img src={`/thumbs/${v.id}.jpg`} alt="" loading="lazy" />
              <div className="t" title={v.title}>{v.title}</div>
              <div className="btns">
                <button onClick={() => run(api('PATCH', `/api/channels/${c.id}`, { icon: v.id }))} disabled={c.icon === v.id}>{c.icon === v.id ? 'icon ✓' : 'use as icon'}</button>
                <button className="danger" onClick={() => run(api('DELETE', `/api/channels/${c.id}/videos/${v.id}`))}>remove</button>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

export default function Admin() {
  const [channels, setChannels] = useState<Channel[]>([])
  const [target, setTarget] = useState(0)
  const [status, setStatus] = useState<Status | null>(null)
  const [q, setQ] = useState('')
  const [results, setResults] = useState<SearchResult[]>([])
  const [busy, setBusy] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [newName, setNewName] = useState('')
  const [added, setAdded] = useState<Set<string>>(new Set())

  const refresh = () =>
    api<Channel[]>('GET', '/api/channels').then((cs) => {
      setChannels(cs)
      setTarget((t) => (cs.some((c) => c.id === t) ? t : cs[0]?.id ?? 0))
    })

  useEffect(() => { refresh() }, [])
  useEffect(() => {
    let stop = false
    const poll = async () => {
      while (!stop) {
        const s = await api<Status>('GET', '/api/status').catch(() => null)
        if (s) setStatus(s)
        if (s?.ready || s?.error) return
        await new Promise((r) => setTimeout(r, 1000))
      }
    }
    poll()
    return () => { stop = true }
  }, [])

  const fail = (e: Error) => setMsg({ ok: false, text: e.message })

  const search = async () => {
    if (!q.trim()) return
    setBusy('search')
    setMsg(null)
    try {
      if (/^https?:\/\//.test(q.trim())) {
        await addUrl(q.trim())
        setQ('')
      } else {
        setResults(await api<SearchResult[]>('GET', '/api/search?q=' + encodeURIComponent(q)))
      }
    } catch (e) { fail(e as Error) }
    setBusy('')
  }

  const addUrl = async (url: string) => {
    if (!target) throw new Error('Create a channel first')
    const r = await api<{ found: number; added: number }>('POST', `/api/channels/${target}/videos`, { url })
    setMsg({ ok: true, text: `Added ${r.added} of ${r.found} video(s)` })
    await refresh()
  }

  const addResult = async (r: SearchResult) => {
    setBusy(r.id)
    try {
      await addUrl(watch(r.id))
      setAdded((s) => new Set(s).add(r.id + ':' + target))
    } catch (e) { fail(e as Error) }
    setBusy('')
  }

  const create = async () => {
    if (!newName.trim()) return
    try {
      const { id } = await api<{ id: number }>('POST', '/api/channels', { name: newName.trim() })
      setNewName('')
      await refresh()
      setTarget(id)
    } catch (e) { fail(e as Error) }
  }

  return (
    <div className="admin">
      <h1>Little Reel</h1>
      {status && !status.ready && (
        <div className={'banner' + (status.error ? ' err' : '')}>
          {status.error ? status.error : `Setting up ${status.tool || 'tools'}… ${status.percent}%`}
        </div>
      )}
      <div className="bar">
        <label>Add to channel:</label>
        <select value={target} onChange={(e) => setTarget(+e.target.value)}>
          {channels.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
        </select>
        <input placeholder="New channel name" value={newName} onChange={(e) => setNewName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && create()} />
        <button onClick={create}>Create</button>
      </div>
      <div className="cols">
        <div className="card">
          <h2>Search YouTube, or paste a video / playlist / channel URL</h2>
          <div className="search">
            <input value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && search()} placeholder="Search or paste URL" />
            <button className="primary" onClick={search} disabled={busy === 'search'}>{busy === 'search' ? '…' : 'Go'}</button>
          </div>
          {msg && <div className={msg.ok ? 'ok' : 'err'}>{msg.text}</div>}
          {results.map((r) => (
            <div className="row" key={r.id}>
              <img src={r.thumb} alt="" loading="lazy" />
              <div className="meta">
                <div className="title">{r.title}</div>
                <div className="sub">{r.channel} · {r.duration ? dur(r.duration) : ''}</div>
              </div>
              <div className="acts">
                <button className="primary" disabled={busy === r.id || added.has(r.id + ':' + target)} onClick={() => addResult(r)}>
                  {added.has(r.id + ':' + target) ? 'Added ✓' : busy === r.id ? '…' : 'Add'}
                </button>
                <a href={watch(r.id)} target="_blank" rel="noopener noreferrer">Play ↗</a>
              </div>
            </div>
          ))}
        </div>
        <div className="card">
          <h2>Channels</h2>
          {channels.length === 0 && <div className="sub">No channels yet. Create one above.</div>}
          {channels.map((c) => <ChannelCard key={c.id} c={c} onChange={refresh} />)}
        </div>
      </div>
    </div>
  )
}
