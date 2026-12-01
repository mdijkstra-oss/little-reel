import { useEffect, useState } from 'react'
import './admin.css'
import { api, Channel, SearchResult, Status, Video } from './api'

const watch = (id: string) => 'https://www.youtube.com/watch?v=' + id
const dur = (s: number) => (s >= 3600 ? Math.floor(s / 3600) + ':' : '') + String(Math.floor((s % 3600) / 60)).padStart(s >= 3600 ? 2 : 1, '0') + ':' + String(s % 60).padStart(2, '0')

function ChannelCard({ c, active, onActivate, onChange }: { c: Channel; active: boolean; onActivate: () => void; onChange: () => void }) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState(c.name)
  const [vids, setVids] = useState<Video[]>([])
  const [err, setErr] = useState('')

  const load = () => api<Video[]>('GET', `/api/channels/${c.id}/videos`).then(setVids).catch((e) => setErr(e.message))
  useEffect(() => { if (open) load() }, [open, c.count])
  useEffect(() => setName(c.name), [c.name])

  const run = (p: Promise<unknown>) => p.then(() => { setErr(''); onChange() }).catch((e) => setErr(e.message))

  return (
    <div className={'chan' + (active ? ' active' : '')}>
      <div className={'chead' + (active ? ' active' : '')} onClick={onActivate}>
        <span className={'radio' + (active ? ' on' : '')} />
        {c.icon ? <img src={`/thumbs/${c.icon}.jpg`} alt="" /> : <div className="noicon" />}
        <input
          className="name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          onBlur={() => name.trim() && name !== c.name && run(api('PATCH', `/api/channels/${c.id}`, { name: name.trim() }))}
        />
        {active && <span className="badge">adding here</span>}
        <button onClick={(e) => { e.stopPropagation(); setOpen(!open) }}>{c.count} video{c.count === 1 ? '' : 's'} {open ? '▴' : '▾'}</button>
        <button className="danger" onClick={(e) => { e.stopPropagation(); if (confirm(`Delete "${c.name}"?`)) run(api('DELETE', `/api/channels/${c.id}`)) }}>Delete</button>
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
  const [fromUrl, setFromUrl] = useState(false)
  const [searched, setSearched] = useState(false)
  const activeName = channels.find((c) => c.id === target)?.name ?? 'a channel'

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
      const isUrl = /^https?:\/\//.test(q.trim())
      setResults(await api<SearchResult[]>('GET', (isUrl ? '/api/resolve?url=' : '/api/search?q=') + encodeURIComponent(q.trim())))
      setFromUrl(isUrl)
      setSearched(true)
    } catch (e) { fail(e as Error) }
    setBusy('')
  }

  const addUrl = async (url: string) => {
    if (!target) throw new Error('Create a channel first')
    const r = await api<{ found: number; added: number }>('POST', `/api/channels/${target}/videos`, { url })
    setMsg({ ok: true, text: `Added ${r.added} of ${r.found} video(s)` })
    await refresh()
  }

  const addAll = async () => {
    setBusy('all')
    try {
      await addUrl(q.trim())
      setAdded((s) => new Set([...s, ...results.map((r) => r.id + ':' + target)]))
    } catch (e) { fail(e as Error) }
    setBusy('')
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
        <span>Adding to: <b className="chip">{channels.length ? activeName : 'create a channel first'}</b></span>
        <input placeholder="New channel name" value={newName} onChange={(e) => setNewName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && create()} />
        <button onClick={create}>Create</button>
      </div>
      <div className="cols">
        <div className="card">
          <h2>Search YouTube, or paste a video / playlist / channel URL</h2>
          <div className="search">
            <input value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && search()} placeholder="Search or paste URL" />
            <button className="primary" onClick={search} disabled={busy === 'search'}>{busy === 'search' ? <span className="spin" /> : 'Go'}</button>
          </div>
          {msg && <div className={msg.ok ? 'ok' : 'err'}>{msg.text}</div>}
          {busy === 'search' && (
            <div className="loading"><span className="spin" /> {/^https?:\/\//.test(q.trim()) ? 'Loading list…' : 'Searching YouTube…'}</div>
          )}
          {busy !== 'search' && searched && results.length === 0 && <div className="sub" style={{ padding: '12px 0' }}>Nothing found (shorts are skipped).</div>}
          {busy !== 'search' && fromUrl && results.length > 1 && (
            <div className="addall">
              <span>{results.length} videos in this list</span>
              <button className="primary" disabled={busy === 'all' || !target} onClick={addAll}>
                {busy === 'all' ? <span className="spin" /> : `Add all ${results.length} to ${activeName}`}
              </button>
            </div>
          )}
          {busy !== 'search' && results.map((r) => (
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
          {channels.map((c) => <ChannelCard key={c.id} c={c} active={c.id === target} onActivate={() => setTarget(c.id)} onChange={refresh} />)}
        </div>
      </div>
    </div>
  )
}
