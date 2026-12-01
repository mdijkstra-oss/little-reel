import { useEffect, useMemo, useRef, useState } from 'react'
import './kid.css'
import { api, Channel, SearchResult, Video } from './api'

const COLS = ['#31d843', '#4be03a', '#8fe02e', '#d8e022', '#ffc41a', '#ff8a1a', '#ff3b2f']
const hue = (id: number) => (id * 67 + 20) % 360
const tint = (id: number) =>
  ({ '--c1': 'hsl(' + hue(id) + ' 85% 62%)', '--c2': 'hsl(' + hue(id) + ' 80% 42%)' }) as React.CSSProperties

const isNight = () => {
  const q = new URLSearchParams(location.search).get('mode')
  const h = new Date().getHours()
  return q ? q === 'night' : h >= 18 || h < 7
}

type Play = { on: boolean; channel: number; video: string; paused: boolean; seq: number }
const OFF: Play = { on: false, channel: 0, video: '', paused: false, seq: 0 }

// Admin pages get their own private session, so they are "alone"; everyone else shares "main".
const adminSession = (() => {
  let id = sessionStorage.getItem('lr-session')
  if (!id) {
    id = Math.random().toString(36).slice(2, 12)
    sessionStorage.setItem('lr-session', id)
  }
  return id
})()

function usePlay(session: string) {
  const [st, setSt] = useState<Play>(OFF)
  useEffect(() => {
    const es = new EventSource('/api/state?session=' + encodeURIComponent(session))
    es.onmessage = (e) => setSt(JSON.parse(e.data))
    return () => es.close()
  }, [session])
  const send = (c: Record<string, unknown>) =>
    api<Play>('POST', '/api/control?session=' + encodeURIComponent(session), c).catch(() => undefined)
  return [st, send] as const
}

type Crop = { iw: number; ih: number; w: number; h: number; x: number; y: number }
const BOX = { w: 720, h: 405 }
const CARD = { w: 272, h: 153, pad: 20 }
const CARD_SCALE = CARD.w / BOX.w
const CARD_Y = (BOX.h - CARD.h) / 2

// Zooms to the real picture of videos with black bars baked in. undefined = not known yet: stay hidden.
function videoStyle(crop: Crop | null | undefined): React.CSSProperties {
  if (crop === undefined) return { opacity: 0 }
  if (!crop || (crop.w === crop.iw && crop.h === crop.ih)) return {}
  const s = Math.min(BOX.w / crop.w, BOX.h / crop.h)
  return {
    inset: 'auto',
    objectFit: 'fill',
    width: crop.iw * s,
    height: crop.ih * s,
    left: (BOX.w - crop.w * s) / 2 - crop.x * s,
    top: (BOX.h - crop.h * s) / 2 - crop.y * s,
  }
}

// While a video loads: its thumbnail, slightly dimmed, with bouncing dots. Fades out once it plays.
function Preview({ id, loading }: { id: string; loading: boolean }) {
  const [ok, setOk] = useState(true)
  const [gone, setGone] = useState(false)
  useEffect(() => setOk(true), [id])
  useEffect(() => { if (loading) setGone(false) }, [loading])
  if (gone) return null
  return (
    <div className={'preview' + (loading ? '' : ' done')} onTransitionEnd={() => !loading && setGone(true)}>
      {ok && id && <img src={`/thumbs/${id}.jpg`} alt="" onError={() => setOk(false)} />}
      <div className="dots"><i /><i /><i /></div>
    </div>
  )
}

// Wordmark made like a die-struck enamel pin, one piece: all raised gold is drawn as one merged body (letters and
// reel rim fuse where they touch), then the enamel areas sit recessed inside it.
const WORDS = [
  { x: 16, y: 96, size: 74, text: 'Little' },
  { x: 78, y: 168, size: 82, text: 'Reel' },
]
const REEL = { cx: 42, cy: 148, rim: 35, enamel: 31 }

function Logo() {
  const t = (w: (typeof WORDS)[number]) => (
    <text key={w.text} x={w.x} y={w.y} fontSize={w.size} className="script">{w.text}</text>
  )
  const round = { strokeLinejoin: 'round' as const, strokeLinecap: 'round' as const }
  return (
    <svg className="logo" viewBox="0 0 240 200" aria-hidden>
      <defs>
        <linearGradient id="metal" gradientUnits="userSpaceOnUse" x1="0" y1="30" x2="0" y2="192">
          <stop offset="0" stopColor="#fff0b0" />
          <stop offset=".5" stopColor="#e2b44a" />
          <stop offset="1" stopColor="#a8761c" />
        </linearGradient>
        <linearGradient id="enamel" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fffaf0" />
          <stop offset="1" stopColor="#f3dcae" />
        </linearGradient>
      </defs>
      <g transform="translate(0 5)" fill="#6b4a0c" stroke="#6b4a0c" strokeWidth="15" {...round}>
        {WORDS.map(t)}
        <circle cx={REEL.cx} cy={REEL.cy} r={REEL.rim} />
      </g>
      <g fill="url(#metal)" stroke="url(#metal)" strokeWidth="12" {...round}>
        {WORDS.map(t)}
        <circle cx={REEL.cx} cy={REEL.cy} r={REEL.rim} />
      </g>
      <g fill="url(#enamel)" stroke="#6b4a0c" strokeWidth="2.6" {...round}>{WORDS.map(t)}</g>
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel + 1.4} fill="#6b4a0c" />
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel} fill="#13595a" />
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel} fill="none" stroke="#2fc7c0" strokeWidth="2.4" />
      {Array.from({ length: 6 }, (_, i) => {
        const a = (i * Math.PI) / 3 - Math.PI / 2
        return <circle key={i} cx={REEL.cx + Math.cos(a) * 17.5} cy={REEL.cy + Math.sin(a) * 17.5} r="7" fill="#fff3d6" stroke="#6b4a0c" strokeWidth="1.4" />
      })}
      <circle cx={REEL.cx} cy={REEL.cy} r="6.2" fill="url(#metal)" stroke="#6b4a0c" strokeWidth="1.6" />
      <path d={`M${REEL.cx - 22} ${REEL.cy - 14} A 26 26 0 0 1 ${REEL.cx + 4} ${REEL.cy - 26}`} fill="none" stroke="rgba(255,255,255,.45)" strokeWidth="3.4" strokeLinecap="round" />
    </svg>
  )
}

const Arrows = ({ fill, stroke }: { fill: string; stroke: string }) => (
  <svg viewBox="0 0 210 120">
    <path d="M20 12 L96 60 L20 108Z M104 12 L180 60 L104 108Z" fill={fill} stroke={stroke} strokeWidth="12" strokeLinejoin="round" />
    <rect x="178" y="12" width="20" height="96" rx="8" fill={fill} stroke={stroke} strokeWidth="12" />
  </svg>
)

export default function Kid() {
  const screen = useMemo(() => new URLSearchParams(location.search).has('screen'), [])
  const [path, setPath] = useState(location.pathname)
  const admin = path.startsWith('/admin')
  const [st, send] = usePlay(admin ? adminSession : 'main')

  const [all, setAll] = useState<Channel[]>([])
  const [loaded, setLoaded] = useState(false)
  const [tuning, setTuning] = useState(false)
  const [open, setOpen] = useState(false)
  const [level, setLevel] = useState(screen ? 4 : -1)
  const [night, setNight] = useState(isNight)
  const [scale, setScale] = useState(1)
  const [crop, setCrop] = useState<Crop | null | undefined>(undefined)
  const [blocked, setBlocked] = useState(false)
  const [browse, setBrowse] = useState(false)
  const [source, setSource] = useState<'channel' | 'search'>('channel')
  const [browseVids, setBrowseVids] = useState<Video[]>([])
  const [browseCur, setBrowseCur] = useState<Video | null>(null)
  const [memb, setMemb] = useState<Set<string>>(new Set())
  const [results, setResults] = useState<SearchResult[]>([])
  const [q, setQ] = useState('')
  const [searching, setSearching] = useState(false)
  const [searchErr, setSearchErr] = useState('')
  const [fromUrl, setFromUrl] = useState(false)
  const [naming, setNaming] = useState<{ id: number | null; value: string } | null>(null)
  const [zoomFrom, setZoomFrom] = useState<{ x: number; y: number } | null>(null)
  const [pressing, setPressing] = useState(false)
  const [hint, setHint] = useState({ text: '', on: false })

  const tuneStart = useRef(0)
  const errors = useRef(0)
  const drag = useRef(false)
  const scrollX = useRef(0)
  const scrollTimer = useRef(0)
  const idleTimer = useRef(0)
  const press = useRef<{ x: number; y: number; timer: number } | null>(null)
  const vref = useRef<HTMLVideoElement>(null)
  const volRef = useRef<HTMLDivElement>(null)
  const vidBox = useRef<HTMLDivElement>(null)
  const screenRef = useRef<HTMLDivElement>(null)

  const channels = useMemo(() => (admin ? all : all.filter((c) => c.count > 0)), [all, admin])
  const curCh = channels.find((c) => c.id === st.channel) ?? (st.on ? undefined : channels[0])
  const others = channels.filter((c) => c.id !== curCh?.id)
  const plays = screen || admin

  const stars = useMemo(
    () => Array.from({ length: 34 }, () => ({
      left: Math.random() * 100, top: Math.random() * 80,
      s: 10 + Math.random() * 26, d: 1.2 + Math.random() * 2.5, dl: -Math.random() * 3,
    })),
    [],
  )

  const loadChannels = () =>
    api<Channel[]>('GET', '/api/channels')
      .then(setAll)
      .catch(() => {})
      .finally(() => setLoaded(true))

  const go = (p: string) => {
    history.pushState({}, '', p + location.search)
    setPath(p)
  }

  useEffect(() => {
    loadChannels()
    const fit = () => setScale(Math.min(innerWidth / 1366, innerHeight / 768) * 1.05)
    fit()
    addEventListener('resize', fit)
    const pop = () => setPath(location.pathname)
    addEventListener('popstate', pop)
    const block = (e: Event) => {
      if (!(e.target as Element | null)?.closest?.('input,textarea')) e.preventDefault()
    }
    const evs = ['keydown', 'keyup', 'keypress', 'contextmenu', 'gesturestart', 'dblclick']
    evs.forEach((e) => addEventListener(e, block, { passive: false }))
    const blockTouch = (e: TouchEvent) => {
      if (!(e.target as Element | null)?.closest?.('.strip')) e.preventDefault()
    }
    document.addEventListener('touchmove', blockTouch, { passive: false })
    const clock = setInterval(() => setNight(isNight()), 5 * 60 * 1000)
    return () => {
      removeEventListener('resize', fit)
      removeEventListener('popstate', pop)
      evs.forEach((e) => removeEventListener(e, block))
      document.removeEventListener('touchmove', blockTouch)
      clearInterval(clock)
    }
  }, [])

  // Entering /admin: start from what the TV is doing, then be alone. Leaving: back to the shared TV, muted if a remote.
  useEffect(() => {
    if (admin) {
      send({ cmd: 'sync' })
      setLevel((l) => (l < 0 ? 4 : l))
    } else {
      setBrowse(false)
      setNaming(null)
      if (!screen) setLevel(-1)
    }
  }, [admin])

  useEffect(() => {
    const v = vref.current
    if (!v) return
    v.muted = level < 0
    if (level >= 0) v.volume = (level + 1) / 7
  }, [level, st.seq, st.video])

  useEffect(() => {
    setTuning(true)
    tuneStart.current = Date.now()
    setBlocked(false)
    errors.current = 0
  }, [st.seq])

  useEffect(() => {
    const v = vref.current
    if (!v) return
    if (st.paused) v.pause()
    else if (v.paused) v.play().catch(() => setBlocked(true))
  }, [st.paused, st.seq, st.video])

  useEffect(() => {
    if (!st.video) return
    let stale = false
    setCrop(undefined)
    api<Crop>('GET', '/api/videos/' + st.video + '/crop')
      .then((c) => !stale && setCrop(c))
      .catch(() => !stale && setCrop(null))
    return () => { stale = true }
  }, [st.video])

  // Changing channel while the list is open: the channel list closes, the search list re-marks what is in the new channel.
  useEffect(() => {
    if (!browse) return
    if (source === 'channel') {
      closeBrowse()
      return
    }
    api<Video[]>('GET', '/api/channels/' + st.channel + '/videos')
      .then((vs) => setMemb(new Set(vs.map((v) => v.id))))
      .catch(() => {})
  }, [st.channel])

  const loading = !!st.video && (tuning || crop === undefined)
  const showPlay = !st.video || st.paused || blocked

  const act = {
    next: () => send({ cmd: 'next' }),
    back: () => send({ cmd: 'back' }),
    channel: (id: number) => send({ cmd: 'channel', channel: id }),
    video: (id: string) => send({ cmd: 'video', channel: st.channel, video: id }),
    start: () => send({ cmd: 'start' }),
    toggle: () => send({ cmd: st.paused ? 'resume' : 'pause' }),
  }

  const resetVidBox = () => {
    clearTimeout(scrollTimer.current)
    clearTimeout(idleTimer.current)
    if (vidBox.current) vidBox.current.style.transition = ''
  }

  const closeBrowse = () => {
    resetVidBox()
    setBrowse(false)
    setSource('channel')
  }

  const armIdle = () => {
    clearTimeout(idleTimer.current)
    if (!admin) idleTimer.current = window.setTimeout(closeBrowse, 20000)
  }

  const openBrowse = async (mode: 'channel' | 'search' = 'channel') => {
    setSearchErr('')
    const vs = st.channel ? await api<Video[]>('GET', '/api/channels/' + st.channel + '/videos').catch(() => []) : []
    const i = vs.findIndex((v) => v.id === st.video)
    setBrowseVids(i < 0 ? vs : [...vs.slice(i + 1), ...vs.slice(0, i)])
    setBrowseCur(i < 0 ? null : vs[i])
    setMemb(new Set(vs.map((v) => v.id)))
    setSource(mode)
    setHint({ text: '', on: false })
    scrollX.current = 0
    setBrowse(true)
    armIdle()
  }

  const pickCard = (v: Video, el: HTMLElement) => {
    if (admin && source === 'search') {
      act.video(v.id)
      return
    }
    const s = screenRef.current!.getBoundingClientRect()
    const c = el.getBoundingClientRect()
    const k = s.width / BOX.w
    resetVidBox()
    setZoomFrom({ x: (c.left - s.left) / k, y: (c.top - s.top) / k })
    setBrowse(false)
    act.video(v.id)
    requestAnimationFrame(() => requestAnimationFrame(() => setZoomFrom(null)))
  }

  const onStripScroll = (e: React.UIEvent<HTMLDivElement>) => {
    scrollX.current = e.currentTarget.scrollLeft
    const v = vidBox.current
    if (!v) return
    v.style.transition = 'none'
    v.style.transform = 'translate(' + (CARD.pad - scrollX.current) + 'px, ' + CARD_Y + 'px) scale(' + CARD_SCALE + ')'
    clearTimeout(scrollTimer.current)
    scrollTimer.current = window.setTimeout(() => { v.style.transition = '' }, 120)
    armIdle()
  }

  const cancelPress = () => {
    if (press.current) clearTimeout(press.current.timer)
    press.current = null
    setPressing(false)
  }

  const onScreenDown = (e: React.PointerEvent) => {
    if (browse || naming) return
    if (st.video) setPressing(true)
    press.current = {
      x: e.clientX,
      y: e.clientY,
      timer: window.setTimeout(() => {
        if (st.video) { cancelPress(); openBrowse() }
      }, 600),
    }
  }

  const onScreenMove = (e: React.PointerEvent) => {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 14) cancelPress()
  }

  // A short tap: start from the big button, otherwise pause or resume.
  const onScreenUp = () => {
    if (!press.current) return
    cancelPress()
    if (!st.video) {
      if (!admin && channels.length) act.start()
      return
    }
    const v = vref.current
    if (blocked) {
      v?.play().then(() => setBlocked(false)).catch(() => {})
      if (st.paused) act.toggle()
      return
    }
    act.toggle()
  }

  const setFromX = (e: React.PointerEvent) => {
    const r = volRef.current!.getBoundingClientRect()
    setLevel(Math.max(0, Math.min(6, Math.floor(((e.clientX - r.left) / r.width) * 7))))
  }

  const toggleMenu = () => {
    if (!open) loadChannels()
    setOpen(!open)
  }

  // ---- admin: channels ----
  const submitName = async () => {
    if (!naming || !naming.value.trim()) return
    const name = naming.value.trim()
    if (naming.id === null) {
      const { id } = await api<{ id: number }>('POST', '/api/channels', { name })
      await loadChannels()
      act.channel(id)
    } else {
      await api('PATCH', '/api/channels/' + naming.id, { name })
      await loadChannels()
    }
    setNaming(null)
    setOpen(false)
  }

  const removeChannel = async (c: Channel) => {
    if (!confirm('Delete "' + c.name + '"? The videos stay available to add again.')) return
    await api('DELETE', '/api/channels/' + c.id)
    await loadChannels()
  }

  // ---- admin: videos ----
  const toggleMember = async (v: Video) => {
    if (!st.channel) return
    const adding = !memb.has(v.id)
    const mark = (on: boolean) => setMemb((s) => { const n = new Set(s); if (on) n.add(v.id); else n.delete(v.id); return n })
    mark(adding)
    try {
      if (adding) await api('POST', '/api/channels/' + st.channel + '/videos', { videos: [{ id: v.id, title: v.title, channel: v.channel, duration: v.duration }] })
      else await api('DELETE', '/api/channels/' + st.channel + '/videos/' + v.id)
      loadChannels()
    } catch (e) {
      mark(!adding)
      setSearchErr((e as Error).message)
    }
  }

  const setIcon = async (v: Video) => {
    await api('PATCH', '/api/channels/' + st.channel, { icon: v.id })
    loadChannels()
  }

  const runSearch = async () => {
    const text = q.trim()
    if (!text) return
    setSearching(true)
    setSearchErr('')
    try {
      const isUrl = /^https?:\/\//.test(text)
      setResults(await api<SearchResult[]>('GET', (isUrl ? '/api/resolve?url=' : '/api/search?q=') + encodeURIComponent(text)))
      setFromUrl(isUrl)
      scrollX.current = 0
      stripEl()?.scrollTo({ left: 0 })
    } catch (e) {
      setSearchErr((e as Error).message)
    }
    setSearching(false)
  }

  const stripEl = () => screenRef.current?.querySelector<HTMLDivElement>('.strip')

  const addAll = async () => {
    if (!st.channel) return
    setSearching(true)
    try {
      await api('POST', '/api/channels/' + st.channel + '/videos', { videos: results.map((r) => ({ id: r.id, title: r.title, channel: r.channel, duration: r.duration })) })
      setMemb((s) => new Set([...s, ...results.map((r) => r.id)]))
      loadChannels()
    } catch (e) {
      setSearchErr((e as Error).message)
    }
    setSearching(false)
  }

  const cards: Video[] = source === 'search' ? results : browseVids
  const options: ({ ch: Channel } | { plus: true })[] = [...others.map((ch) => ({ ch })), ...(admin ? [{ plus: true as const }] : [])]
  const iconOf = (c?: Channel) => (c && c.icon ? '/thumbs/' + c.icon + '.jpg' : '')

  return (
    <div className={'kid' + (night ? ' night' : '')}>
      <div id="sky">
        <div className="day-only sun">
          <svg viewBox="0 0 100 100">
            <g stroke="#ffb703" strokeWidth="7" strokeLinecap="round">
              {Array.from({ length: 12 }, (_, i) => (
                <line key={i} x1="50" y1="2" x2="50" y2="14" transform={'rotate(' + i * 30 + ' 50 50)'} />
              ))}
            </g>
            <circle cx="50" cy="50" r="30" fill="#ffd23f" stroke="#ffb703" strokeWidth="4" />
          </svg>
        </div>
        <div className="night-only moon">
          <svg viewBox="0 0 100 100" width="100%" height="100%">
            <path d="M66 6A46 46 0 1 0 94 70 38 38 0 0 1 66 6Z" fill="#fff4b8" stroke="#ffe066" strokeWidth="3" />
            <circle cx="40" cy="54" r="3.5" fill="#6a5a1a" />
            <path d="M34 66q7 6 14 0" fill="none" stroke="#6a5a1a" strokeWidth="3" strokeLinecap="round" />
          </svg>
        </div>
        <div className="night-only" style={{ inset: 0 }}>
          {stars.map((s, i) => (
            <i key={i} className="star" style={{ left: s.left + '%', top: s.top + '%', '--s': s.s + 'px', '--d': s.d + 's', '--dl': s.dl + 's' } as React.CSSProperties} />
          ))}
        </div>
        <div className="hill" style={{ left: '-10%', width: '60%', height: 260 }} />
        <div className="hill b" style={{ left: '30%', width: '80%', height: 230 }} />
        <div className="hill" style={{ left: '70%', width: '50%', height: 280 }} />
        {[
          ['12%', 260, 110, -30], ['62%', 200, 150, -90], ['30%', 320, 130, -60], ['78%', 240, 170, -10],
        ].map(([y, w, d, dl], i) => (
          <div key={i} className="cloud" style={{ '--y': y, '--w': w + 'px', '--d': d + 's', '--dl': dl + 's' } as React.CSSProperties}><i /></div>
        ))}
      </div>

      {admin && (
        <div className="adminbar">
          <b>Edit mode</b>
          <span>{all.find((c) => c.id === st.channel)?.name ?? 'no channel yet'}</span>
          <button onClick={() => (browse && source === 'search' ? closeBrowse() : openBrowse('search'))}>
            <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" strokeLinecap="round"><circle cx="10" cy="10" r="6.5" /><path d="M15 15l6 6" /></svg>
            Search
          </button>
          <button onClick={() => go('/')}>To player ›</button>
        </div>
      )}

      <div id="stage" style={{ transform: 'translate(-50%,-50%) scale(' + scale + ')' }}>
        <div className={'shell' + (open ? ' open' : '')}>
          <div className="bezel">
            <div
              className={'screen' + (pressing ? ' pressing' : '')}
              ref={screenRef}
              onPointerDown={onScreenDown}
              onPointerMove={onScreenMove}
              onPointerUp={onScreenUp}
              onPointerCancel={cancelPress}
              onPointerLeave={cancelPress}
            >
              <div
                className={'vid' + (browse || zoomFrom ? ' card' : '')}
                ref={vidBox}
                style={{
                  transformOrigin: '0 0',
                  transform: browse
                    ? 'translate(' + (CARD.pad - scrollX.current) + 'px, ' + CARD_Y + 'px) scale(' + CARD_SCALE + ')'
                    : zoomFrom
                      ? 'translate(' + zoomFrom.x + 'px, ' + zoomFrom.y + 'px) scale(' + CARD_SCALE + ')'
                      : undefined,
                  transition: zoomFrom ? 'none' : undefined,
                }}
              >
                {st.video && (
                  <video
                    key={st.seq}
                    ref={vref}
                    src={'/api/videos/' + st.video + '/stream'}
                    autoPlay
                    playsInline
                    style={videoStyle(crop)}
                    onCanPlay={(e) => !st.paused && e.currentTarget.paused && e.currentTarget.play().catch(() => setBlocked(true))}
                    onPlaying={() => {
                      errors.current = 0
                      setTimeout(() => setTuning(false), Math.max(0, 300 - (Date.now() - tuneStart.current)))
                    }}
                    onEnded={() => plays && send({ cmd: 'ended', seq: st.seq })}
                    onError={() => {
                      if (plays && ++errors.current <= 3) setTimeout(act.next, 1500)
                    }}
                  />
                )}
                <Preview id={st.video} loading={loading} />
              </div>
              {browse && (
                <div
                  className={'strip' + (admin ? ' admin' : '')}
                  onScroll={onStripScroll}
                  onPointerDown={armIdle}
                  onClick={(e) => e.target === e.currentTarget && closeBrowse()}
                >
                  <div
                    className="card current"
                    onClick={closeBrowse}
                    onPointerEnter={(e) => e.pointerType === 'mouse' && browseCur && setHint({ text: browseCur.title, on: true })}
                    onPointerLeave={() => setHint((h) => ({ ...h, on: false }))}
                  />
                  {cards.map((v) => (
                    <div
                      key={v.id}
                      className={'card' + (admin && memb.has(v.id) ? ' member' : '')}
                      onClick={(e) => pickCard(v, e.currentTarget)}
                      onPointerEnter={(e) => e.pointerType === 'mouse' && setHint({ text: v.title, on: true })}
                      onPointerLeave={() => setHint((h) => ({ ...h, on: false }))}
                    >
                      <img src={'/thumbs/' + v.id + '.jpg'} alt="" loading="lazy" decoding="async" onError={(e) => ((e.target as HTMLImageElement).src = 'https://i.ytimg.com/vi/' + v.id + '/mqdefault.jpg')} />
                      {admin && (
                        <>
                          <button className={'dot add' + (memb.has(v.id) ? ' on' : '')} title={memb.has(v.id) ? 'Remove from channel' : 'Add to channel'} onClick={(e) => { e.stopPropagation(); toggleMember(v) }}>
                            {memb.has(v.id) ? '✓' : '+'}
                          </button>
                          {memb.has(v.id) && (
                            <button className="dot icon" title="Use as the channel icon" onClick={(e) => { e.stopPropagation(); setIcon(v) }}>★</button>
                          )}
                        </>
                      )}
                    </div>
                  ))}
                  <div className="endpad" />
                </div>
              )}
              {browse && admin && source === 'search' && (
                <div className="searchbar">
                  <input value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && runSearch()} placeholder="Search YouTube or paste a link" autoFocus />
                  <button onClick={runSearch} disabled={searching}>{searching ? <span className="spin" /> : 'Go'}</button>
                  {fromUrl && results.length > 1 && <button className="all" onClick={addAll} disabled={searching}>Add all {results.length}</button>}
                </div>
              )}
              {browse && <div className={'hint' + (hint.on ? ' on' : '') + (source === 'search' ? ' low' : '')}>{searchErr || hint.text}</div>}
              {naming && (
                <div className="namebox" onPointerDown={(e) => e.stopPropagation()} onPointerUp={(e) => e.stopPropagation()}>
                  <input
                    autoFocus
                    value={naming.value}
                    placeholder="Channel name"
                    onChange={(e) => setNaming({ ...naming, value: e.target.value })}
                    onKeyDown={(e) => { if (e.key === 'Enter') submitName(); if (e.key === 'Escape') setNaming(null) }}
                  />
                  <button onClick={submitName}>✓</button>
                  <button onClick={() => setNaming(null)}>✕</button>
                </div>
              )}
              {showPlay && !naming && !browse && (
                <div className={'power' + (st.video ? ' paused' : '')}>
                  {!loaded ? null : st.video || (!admin && channels.length) ? (
                    <span className="tri">
                      <svg width="70" height="70" viewBox="0 0 100 100"><path d="M28 12 L88 50 L28 88Z" fill="#fff8d6" stroke="#9a5d00" strokeWidth="10" strokeLinejoin="round" /></svg>
                    </span>
                  ) : (
                    <span>{admin ? (st.channel ? 'Empty channel: press Search above to add videos' : 'Open the circle menu, press + to make a channel') : 'Nothing to watch yet. Parents: open /admin'}</span>
                  )}
                </div>
              )}
            </div>
          </div>

          <button className="btn back" onClick={() => { closeBrowse(); act.back() }}><Arrows fill="#f1fffd" stroke="#0c6b6b" /></button>
          <button className="btn next" onClick={() => { closeBrowse(); act.next() }}><Arrows fill="#fff8d6" stroke="#9a5d00" /></button>
          <div
            className="vol"
            ref={volRef}
            onPointerDown={(e) => {
              drag.current = true
              setFromX(e)
              try { e.currentTarget.setPointerCapture(e.pointerId) } catch { /* synthetic pointer */ }
            }}
            onPointerMove={(e) => drag.current && setFromX(e)}
            onPointerUp={() => (drag.current = false)}
            onPointerCancel={() => (drag.current = false)}
          >
            {COLS.map((c, i) => (
              <div key={i} className={'seg' + (i <= level ? ' on' : '')} style={{ '--col': c, height: 32 + i * (68 / 6) + '%' } as React.CSSProperties} />
            ))}
          </div>
          <div id="veil" onClick={() => setOpen(false)} />

          <div className="panel">
            <div className="chwell" />
            <div>
              {options.map((o, n) => {
                const a = ((-126 + n * (360 / options.length)) * Math.PI) / 180
                const pos = { '--x': Math.cos(a) * 165 + 'px', '--y': Math.sin(a) * 165 + 'px', '--dl': n * 35 + 'ms' }
                if ('plus' in o) {
                  return (
                    <div key="plus" className="opt plus" role="button" style={pos as React.CSSProperties} onClick={() => setNaming({ id: null, value: '' })}>+</div>
                  )
                }
                const c = o.ch
                return (
                  <div key={c.id} className="opt" role="button" title={admin ? c.name : undefined} style={{ ...tint(c.id), ...pos } as React.CSSProperties} onClick={() => { setOpen(false); act.channel(c.id) }}>
                    {iconOf(c) && <img src={iconOf(c)} alt="" />}
                    {admin && (
                      <>
                        <button className="mini x" title="Delete channel" onClick={(e) => { e.stopPropagation(); removeChannel(c) }}>✕</button>
                        <button className="mini ed" title="Rename channel" onClick={(e) => { e.stopPropagation(); setNaming({ id: c.id, value: c.name }) }}>✎</button>
                      </>
                    )}
                  </div>
                )
              })}
            </div>
            <button className="chbtn" style={tint(curCh?.id ?? 0)} onClick={toggleMenu}>
              {iconOf(curCh) && <img src={iconOf(curCh)} alt="" />}
            </button>
            {admin && open && curCh && (
              <>
                <button className="mini x big" title="Delete channel" onClick={() => removeChannel(curCh)}>✕</button>
                <button className="mini ed big" title="Rename channel" onClick={() => setNaming({ id: curCh.id, value: curCh.name })}>✎</button>
              </>
            )}
            <div className="grille">
              <Logo />
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
