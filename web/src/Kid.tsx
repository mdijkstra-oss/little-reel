import { useEffect, useMemo, useRef, useState } from 'react'
import './kid.css'
import { api, Channel, SearchResult, Status, Video } from './api'
import { gainOf, useVideoVolume } from './loudness'

const COLS = ['#31d843', '#4be03a', '#8fe02e', '#d8e022', '#ffc41a', '#ff8a1a', '#ff3b2f']
const hue = (id: number) => (id * 67 + 20) % 360
const tint = (id: number) =>
  ({ '--c1': 'hsl(' + hue(id) + ' 85% 62%)', '--c2': 'hsl(' + hue(id) + ' 80% 42%)' }) as React.CSSProperties

// Dusk runs 17:15–18:45 and dawn 06:15–07:45, so the old hard switches at 18:00 and 07:00 sit mid-way.
const DUSK = [17 * 60 + 15, 18 * 60 + 45]
const DAWN = [6 * 60 + 15, 7 * 60 + 45]
const clamp = (x: number) => Math.min(1, Math.max(0, x))
const smooth = (x: number) => x * x * (3 - 2 * x)
const darkAt = (min: number) => {
  if (min >= DUSK[0] && min < DUSK[1]) return smooth((min - DUSK[0]) / (DUSK[1] - DUSK[0]))
  if (min >= DAWN[0] && min < DAWN[1]) return 1 - smooth((min - DAWN[0]) / (DAWN[1] - DAWN[0]))
  return min >= DUSK[1] || min < DAWN[0] ? 1 : 0
}
// ?mode=demo plays a whole day in two minutes.
const skyMode = new URLSearchParams(location.search).get('mode')
const darkness = () => {
  if (skyMode === 'night') return 1
  if (skyMode === 'day') return 0
  if (skyMode === 'demo') return darkAt(((Date.now() / 120000) * 1440 + 12 * 60) % 1440)
  const d = new Date()
  return darkAt(d.getHours() * 60 + d.getMinutes() + d.getSeconds() / 60)
}
const PAL: Record<string, [string, string, string]> = {
  '--sky1': ['#5ec3ff', '#6a4fb3', '#0d0b3d'],
  '--sky2': ['#bfeaff', '#ffb06b', '#3a2b86'],
  '--hill1': ['#7fd35a', '#6c9a4c', '#2a2a7a'],
  '--hill2': ['#5cbf4a', '#57824a', '#1d1a5c'],
  '--cloud': ['#ffffff', '#ffc9b0', '#6b63c8'],
}
const mix = (a: string, b: string, t: number) => {
  const p = (s: string, i: number) => parseInt(s.slice(1 + i * 2, 3 + i * 2), 16)
  return '#' + [0, 1, 2].map((i) => Math.round(p(a, i) + (p(b, i) - p(a, i)) * t).toString(16).padStart(2, '0')).join('')
}
const paintSky = (el: HTMLElement, t: number) => {
  for (const [k, [day, dusk, night]] of Object.entries(PAL))
    el.style.setProperty(k, t < 0.5 ? mix(day, dusk, t * 2) : mix(dusk, night, t * 2 - 1))
  el.style.setProperty('--dark', String(t))
  el.style.setProperty('--sun', String(clamp(t / 0.6)))
  el.style.setProperty('--moon', String(clamp((t - 0.4) / 0.6)))
  el.style.setProperty('--stars', String(clamp((t - 0.55) / 0.45)))
}

type Play = { on: boolean; channel: number; video: string; next?: string; paused: boolean; seq: number; dim?: number; vol?: number; lib?: number; boot?: string; update?: boolean; updating?: boolean }
const OFF: Play = { on: false, channel: 0, video: '', paused: false, seq: 0 }

function usePlay(session: string) {
  const [st, setSt] = useState<Play>(OFF)
  const [lost, setLost] = useState(false)
  useEffect(() => {
    let boot = ''
    const es = new EventSource('/api/state?session=' + encodeURIComponent(session))
    es.onmessage = (e) => {
      const p: Play = JSON.parse(e.data)
      // The server was replaced (an update): load the new page.
      if (boot && p.boot && p.boot !== boot) return location.reload()
      if (p.boot) boot = p.boot
      setLost(false)
      setSt(p)
    }
    es.onerror = () => setLost(true)
    return () => es.close()
  }, [session])
  // A short hiccup stays invisible; a longer one shows the test card.
  const [card, setCard] = useState(false)
  useEffect(() => {
    if (!lost) return setCard(false)
    const t = setTimeout(() => setCard(true), 1500)
    return () => clearTimeout(t)
  }, [lost])
  const send = (c: Record<string, unknown>) =>
    api<Play>('POST', '/api/control?session=' + encodeURIComponent(session), c).catch(() => undefined)
  return [st, send, card] as const
}

// On the glass while the server is away (an update, a restart): old TV colour bars. The reel in the speaker spins.
function TestCard({ updating }: { updating: boolean }) {
  return (
    <div className="testcard" onPointerDown={(e) => e.stopPropagation()}>
      <div className="bars" />
      <span className="tag">{updating ? 'Updating…' : 'Please stand by'}</span>
    </div>
  )
}

type Crop = { iw: number; ih: number; w: number; h: number; x: number; y: number }
const BOX = { w: 720, h: 405 }
const CARD = { w: 272, h: 153, pad: 20 }
const CARD_SCALE = CARD.w / BOX.w
const CARD_Y = (BOX.h - CARD.h) / 2

const crops = new Map<string, Promise<Crop | null>>()
const knownCrops = new Map<string, Crop | null>()

// cropOf asks the server once per video. A zero crop means the server gave up waiting, so it is asked again later.
function cropOf(id: string): Promise<Crop | null> {
  let p = crops.get(id)
  if (!p) {
    p = api<Crop>('GET', '/api/videos/' + id + '/crop').then(
      (c) => {
        if (c.iw > 0) knownCrops.set(id, c)
        else crops.delete(id)
        return c
      },
      () => {
        crops.delete(id)
        return null
      },
    )
    crops.set(id, p)
  }
  return p
}

// YouTube thumbnails are always 16:9, with the video's own shape letterboxed into them. This maps the crop of
// the video onto the thumbnail, so the thumbnail fills the same screen shape as the video.
function thumbStyle(crop: Crop | null | undefined, box: Box): React.CSSProperties {
  if (!crop || crop.iw <= 0 || crop.ih <= 0) return {}
  const t = BOX.w / BOX.h
  const tw = Math.max(crop.iw, crop.ih * t)
  const th = tw / t
  const c = { iw: tw, ih: th, w: crop.w, h: crop.h, x: crop.x + (tw - crop.iw) / 2, y: crop.y + (th - crop.ih) / 2 }
  const { transition, ...s } = videoStyle(c, box)
  return s
}

// Zooms to the real picture of videos with black bars baked in. undefined = not known yet: stay hidden.
function videoStyle(crop: Crop | null | undefined, box: Box): React.CSSProperties {
  if (crop === undefined) return { opacity: 0 }
  if (!crop || (crop.w === crop.iw && crop.h === crop.ih && box === BOX)) return {}
  const s = Math.min(box.w / crop.w, box.h / crop.h)
  return {
    inset: 'auto',
    objectFit: 'fill',
    width: crop.iw * s,
    height: crop.ih * s,
    left: (box.w - crop.w * s) / 2 - crop.x * s,
    top: (box.h - crop.h * s) / 2 - crop.y * s,
    transition: 'width .55s ' + MORPH + ', height .55s ' + MORPH + ', left .55s ' + MORPH + ', top .55s ' + MORPH,
  }
}

type Box = { w: number; h: number }
const MORPH = 'cubic-bezier(.3,1.25,.5,1)'

// The glass takes the shape of the real picture: 4:3 for old cartoons, wider for cinema. Near 16:9 stays put.
function screenBox(crop: Crop | null | undefined): Box {
  if (!crop || crop.w <= 0 || crop.h <= 0) return BOX
  const r = Math.min(2.4, Math.max(0.75, crop.w / crop.h))
  if (Math.abs(r / (BOX.w / BOX.h) - 1) < 0.03) return BOX
  return r >= BOX.w / BOX.h ? { w: BOX.w, h: Math.round(BOX.w / r) } : { w: Math.round(BOX.h * r), h: BOX.h }
}

// While a video loads: its thumbnail, slightly dimmed, with bouncing dots. Fades out once it plays.
function Preview({ id, show, crop, box }: { id: string; show: boolean; crop: Crop | null | undefined; box: Box }) {
  const [ok, setOk] = useState(true)
  useEffect(() => setOk(true), [id])
  return (
    <div className={'preview' + (show ? '' : ' done')}>
      {ok && id && <img src={`/thumbs/${id}.jpg`} alt="" style={thumbStyle(crop, box)} onError={() => setOk(false)} />}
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

function Logo({ spinning }: { spinning: boolean }) {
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
      <g className={'reel-spin' + (spinning ? ' on' : '')}>
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel + 1.4} fill="#6b4a0c" />
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel} fill="#13595a" />
      <circle cx={REEL.cx} cy={REEL.cy} r={REEL.enamel} fill="none" stroke="#2fc7c0" strokeWidth="2.4" />
      {Array.from({ length: 6 }, (_, i) => {
        const a = (i * Math.PI) / 3 - Math.PI / 2
        return <circle key={i} cx={REEL.cx + Math.cos(a) * 17.5} cy={REEL.cy + Math.sin(a) * 17.5} r="7" fill="#fff3d6" stroke="#6b4a0c" strokeWidth="1.4" />
      })}
      <circle cx={REEL.cx} cy={REEL.cy} r="6.2" fill="url(#metal)" stroke="#6b4a0c" strokeWidth="1.6" />
      </g>
      <path d={`M${REEL.cx - 22} ${REEL.cy - 14} A 26 26 0 0 1 ${REEL.cx + 4} ${REEL.cy - 26}`} fill="none" stroke="rgba(255,255,255,.45)" strokeWidth="3.4" strokeLinecap="round" />
    </svg>
  )
}

// Neighbours on the 190px ring sit one chord apart. Keep a 12px gap between them.
const optSize = (n: number) => (n < 2 ? 136 : Math.min(136, Math.floor(2 * 190 * Math.sin(Math.PI / n) - 12)))

const Arrows = ({ fill, stroke }: { fill: string; stroke: string }) => (
  <svg viewBox="0 0 210 120">
    <path d="M20 12 L96 60 L20 108Z M104 12 L180 60 L104 108Z" fill={fill} stroke={stroke} strokeWidth="12" strokeLinejoin="round" />
    <rect x="178" y="12" width="20" height="96" rx="8" fill={fill} stroke={stroke} strokeWidth="12" />
  </svg>
)

const E = { w: 190, h: 107, pad: 20, topY: 48, botY: 188 }
const E_SCALE = E.w / BOX.w

export default function Kid() {
  const screen = useMemo(() => new URLSearchParams(location.search).has('screen'), [])
  const [path, setPath] = useState(location.pathname)
  const admin = path.startsWith('/admin')
  // Admin never plays on the TV, so it only listens to the shared state (to start on the playlist the TV is on).
  const [st, send, standBy] = usePlay('main')

  const [all, setAll] = useState<Channel[]>([])
  const [loaded, setLoaded] = useState(false)
  const [tuning, setTuning] = useState(false)
  const [slow, setSlow] = useState(false)
  const [open, setOpen] = useState(false)
  const kidRef = useRef<HTMLDivElement>(null)
  const [dragBright, setDragBright] = useState<number | null>(null)
  const [scale, setScale] = useState(1)
  const [crop, setCrop] = useState<Crop | null | undefined>(undefined)
  const [blocked, setBlocked] = useState(false)
  const [browse, setBrowse] = useState(false)
  const [browseVids, setBrowseVids] = useState<Video[]>([])
  const [browseCur, setBrowseCur] = useState<Video | null>(null)
  const [zoomFrom, setZoomFrom] = useState<{ x: number; y: number } | null>(null)
  const [pressing, setPressing] = useState(false)
  const [updCheck, setUpdCheck] = useState<'idle' | 'busy' | 'none' | 'fail'>('idle')
  const [hint, setHint] = useState({ text: '', on: false })
  const [editing, setEditing] = useState<number | null>(null)
  const [playlist, setPlaylist] = useState<Video[]>([])
  const [nameDraft, setNameDraft] = useState('')
  const [focusName, setFocusName] = useState(false)
  const [results, setResults] = useState<SearchResult[]>([])
  const [q, setQ] = useState('')
  const [searching, setSearching] = useState(false)
  const [searchErr, setSearchErr] = useState('')
  const [fromUrl, setFromUrl] = useState(false)
  const [dnd, setDnd] = useState<{ video: Video; from: 'top' | 'bottom' } | null>(null)
  const [ins, setIns] = useState<{ at: number; x: number } | null>(null)
  const [pop, setPop] = useState<Video | null>(null)
  const [flip, setFlip] = useState(false)
  const [isDraft, setIsDraft] = useState(false)
  const [setup, setSetup] = useState<Status | null>(null)
  const [failed, setFailed] = useState(false)
  // Once a tab has been in edit mode it keeps the switch, so you can flip back. The ?screen page never shows it.
  const [unlocked, setUnlocked] = useState(sessionStorage.getItem('lr-admin') === '1')
  const creating = useRef<Promise<number> | null>(null)

  const tuneStart = useRef(0)
  const blipMin = useRef(0)
  const prevPlay = useRef<{ channel: number; video: string } | null>(null)
  const pickedAt = useRef(0)
  const lastBox = useRef<Box>(BOX)
  const errors = useRef(0)
  const volDrag = useRef(false)
  const scrollX = useRef(0)
  const scrollTimer = useRef(0)
  const lastScroll = useRef(0)
  const idleTimer = useRef(0)
  const press = useRef<{ x: number; y: number; timer: number } | null>(null)
  const vref = useRef<HTMLVideoElement>(null)
  const volRef = useRef<HTMLDivElement>(null)
  const vidBox = useRef<HTMLDivElement>(null)
  const screenRef = useRef<HTMLDivElement>(null)
  const nameRef = useRef<HTMLInputElement>(null)

  const channels = useMemo(() => (admin ? all : all.filter((c) => c.count > 0)), [all, admin])
  const curCh = admin
    ? all.find((c) => c.id === editing)
    : (channels.find((c) => c.id === st.channel) ?? (st.on ? undefined : channels[0]))
  const others = channels.filter((c) => c.id !== curCh?.id)
  const plays = screen
  const inPlaylist = useMemo(() => new Set(playlist.map((v) => v.id)), [playlist])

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
    const popstate = () => setPath(location.pathname)
    addEventListener('popstate', popstate)
    const block = (e: Event) => {
      const k = e as KeyboardEvent
      if (e.type === 'keydown') {
        // Ctrl+Alt+Q turns the kiosk off; F5 and Ctrl+R reload, for a parent at the keyboard.
        if (k.ctrlKey && k.altKey && k.key.toLowerCase() === 'q') api('POST', '/api/quit').catch(() => {})
        if (k.key === 'F5' || (k.ctrlKey && k.key.toLowerCase() === 'r')) return
      }
      if (!(e.target as Element | null)?.closest?.('input,textarea')) e.preventDefault()
    }
    const evs = ['keydown', 'keyup', 'keypress', 'contextmenu', 'gesturestart', 'dblclick']
    evs.forEach((e) => addEventListener(e, block, { passive: false }))
    const blockTouch = (e: TouchEvent) => {
      if (!(e.target as Element | null)?.closest?.('.strip')) e.preventDefault()
    }
    document.addEventListener('touchmove', blockTouch, { passive: false })
    const tick = skyMode === 'demo' ? 100 : 10000
    kidRef.current?.style.setProperty('--tick', tick + 'ms')
    const sky = () => kidRef.current && paintSky(kidRef.current, darkness())
    sky()
    const clock = setInterval(sky, tick)
    return () => {
      removeEventListener('resize', fit)
      removeEventListener('popstate', popstate)
      evs.forEach((e) => removeEventListener(e, block))
      document.removeEventListener('touchmove', blockTouch)
      clearInterval(clock)
    }
  }, [])

  // Playlists or videos changed somewhere (the edit page on another computer): reload the list.
  useEffect(() => {
    if (st.lib) loadChannels()
  }, [st.lib])

  // The first start downloads yt-dlp and friends; say so on the TV instead of failing silently.
  useEffect(() => {
    let stop = false
    const poll = async () => {
      while (!stop) {
        const s = await api<Status>('GET', '/api/status').catch(() => null)
        if (s) setSetup(s)
        if (s?.host) document.title = 'Little Reel: ' + s.host
        if (s?.ready) return
        await new Promise((r) => setTimeout(r, 1000))
      }
    }
    poll()
    return () => { stop = true }
  }, [])

  useEffect(() => {
    setFlip(false)
    if (admin) {
      sessionStorage.setItem('lr-admin', '1')
      setUnlocked(true)
    }
    if (!admin) {
      leaveCurrent()
      setEditing(null)
      setIsDraft(false)
      setPop(null)
    }
  }, [admin])

  // Edit mode opens on the playlist the TV is on, or the first one.
  useEffect(() => {
    if (!admin || editing !== null || isDraft || !loaded) return
    const first = all.find((c) => c.id === st.channel) ?? all[0]
    if (first) selectPlaylist(first.id, first.name)
  }, [admin, loaded, all, st.channel, editing, isDraft])

  useEffect(() => {
    if (focusName && nameRef.current) {
      nameRef.current.focus()
      nameRef.current.select()
      setFocusName(false)
    }
  }, [focusName, editing])

  const level = st.vol ?? 4
  // Brightness is TV state, so every page on the session follows the dial. While dragging, the local value
  // leads and is sent at most every 80ms; it gives way to the server's value once that has caught up.
  const bright = dragBright ?? 1 - (st.dim ?? 0)
  const dialDrag = useRef<{ y: number; b: number; sent: number } | null>(null)
  const sendBright = (b: number) => send({ cmd: 'dim', value: 1 - b })
  useEffect(() => {
    if (!dialDrag.current) setDragBright(null)
  }, [st.dim])
  // A thumbwheel seen edge-on: drag up to brighten, down to darken. 180px of travel covers the whole range.
  const turnDial = (e: React.PointerEvent<HTMLDivElement>) => {
    const d = dialDrag.current
    if (e.type === 'pointerdown') {
      e.currentTarget.setPointerCapture(e.pointerId)
      dialDrag.current = { y: e.clientY, b: bright, sent: 0 }
    } else if (d) {
      const b = clamp(d.b + (d.y - e.clientY) / (180 * scale))
      setDragBright(b)
      if (e.type === 'pointerup' || e.type === 'pointercancel') {
        dialDrag.current = null
        sendBright(b)
      } else if (Date.now() - d.sent > 80) {
        d.sent = Date.now()
        sendBright(b)
      }
    }
  }

  useVideoVolume(vref, st.video, st.seq, ((level + 1) / 7) ** 2)

  // Every switch turns the tube off like an old CRT (the picture folds into a line) and on again. The screen changes
  // shape during that same motion: the fold starts it and the picture unfolds into the new shape. A restart is the shortest, a playlist change the longest. When
  // the video is slow to start the tube comes on with its thumbnail; a card picked from the program list shows its
  // thumbnail at once.
  useEffect(() => {
    const p = prevPlay.current
    prevPlay.current = { channel: st.channel, video: st.video }
    blipMin.current = p?.video === st.video ? 260 : !p || p.channel !== st.channel ? 520 : 330
    setTuning(true)
    tuneStart.current = Date.now()
    setBlocked(false)
    setFailed(false)
    errors.current = 0
    setSlow(Date.now() - pickedAt.current < 2000)
    const t = setTimeout(() => setSlow(true), 700)
    return () => clearTimeout(t)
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
    setCrop(knownCrops.has(st.video) ? knownCrops.get(st.video) : undefined)
    cropOf(st.video).then((c) => !stale && setCrop(c))
    return () => { stale = true }
  }, [st.video])

  useEffect(() => {
    if (!st.next || admin) return
    cropOf(st.next)
    gainOf(st.next).catch(() => {})
  }, [st.next, admin])

  // Changing channel while the program list is open closes it.
  useEffect(() => {
    if (browse) closeBrowse()
  }, [st.channel])

  const loading = !admin && !!st.video && (tuning || crop === undefined)
  const dead = standBy || !!st.updating
  const shut = !admin && !st.paused && !blocked && !dead && !slow && (crop === undefined || tuning)
  // Until the new video's shape is known the screen keeps the old one, so it never jumps to 16:9 and back.
  const target = crop === undefined ? lastBox.current : screenBox(crop)
  const box = !admin && st.video && !browse && !zoomFrom && !dead ? target : BOX
  lastBox.current = box
  const showPlay = !admin && (!st.video || st.paused || blocked) && !browse

  const act = {
    next: () => send({ cmd: 'next' }),
    back: () => {
      send({ cmd: 'back', value: vref.current?.currentTime ?? 0 })
    },
    channel: (id: number) => send({ cmd: 'channel', channel: id }),
    video: (id: string) => send({ cmd: 'video', channel: st.channel, video: id }),
    start: () => send({ cmd: 'start' }),
    toggle: () => send({ cmd: st.paused ? 'resume' : 'pause' }),
  }

  const slot = (sx: number) => 'translate(' + (CARD.pad - sx) + 'px, ' + CARD_Y + 'px) scale(' + CARD_SCALE + ')'

  const resetVidBox = () => {
    clearTimeout(scrollTimer.current)
    clearTimeout(idleTimer.current)
    if (vidBox.current) vidBox.current.style.transition = ''
  }

  const closeBrowse = () => {
    resetVidBox()
    setBrowse(false)
  }

  const armIdle = () => {
    clearTimeout(idleTimer.current)
    idleTimer.current = window.setTimeout(closeBrowse, 20000)
  }

  const openBrowse = async () => {
    const vs = st.channel ? await api<Video[]>('GET', '/api/channels/' + st.channel + '/videos').catch(() => []) : []
    const i = vs.findIndex((v) => v.id === st.video)
    setBrowseVids(i < 0 ? vs : [...vs.slice(i + 1), ...vs.slice(0, i)])
    setBrowseCur(i < 0 ? null : vs[i])
    setHint({ text: '', on: false })
    scrollX.current = 0
    setBrowse(true)
    armIdle()
  }

  const pickCard = (v: Video, el: HTMLElement) => {
    // A tap while the row is still sliding would land on a neighbouring card.
    if (Date.now() - lastScroll.current < 250) return
    const s = screenRef.current!.getBoundingClientRect()
    const c = el.getBoundingClientRect()
    const k = s.width / BOX.w
    resetVidBox()
    setZoomFrom({ x: (c.left - s.left) / k, y: (c.top - s.top) / k })
    pickedAt.current = Date.now()
    setBrowse(false)
    act.video(v.id)
    requestAnimationFrame(() => requestAnimationFrame(() => setZoomFrom(null)))
  }

  const onStripScroll = (e: React.UIEvent<HTMLDivElement>) => {
    lastScroll.current = Date.now()
    scrollX.current = e.currentTarget.scrollLeft
    const v = vidBox.current
    if (!v) return
    v.style.transition = 'none'
    v.style.transform = slot(scrollX.current)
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
    if (admin || browse) return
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
      if (channels.length) act.start()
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
    const i = Math.max(0, Math.min(6, Math.floor(((e.clientX - r.left) / r.width) * 7)))
    if (i !== level) send({ cmd: 'volume', value: i })
  }

  const toggleMenu = () => {
    if (!open) loadChannels()
    setOpen(!open)
  }

  // ---- admin: playlists ----
  // A playlist with no videos is discarded: a new one is only a draft until its first video is added,
  // and one that was emptied is deleted (by the server, only if still empty) when you leave it.
  const leaveCurrent = () => {
    if (editing !== null) api('DELETE', '/api/channels/' + editing + '?ifEmpty=1').catch(() => {}).then(loadChannels)
  }

  const selectPlaylist = async (id: number, name?: string) => {
    if (id !== editing) leaveCurrent()
    setOpen(false)
    setPop(null)
    setIsDraft(false)
    setEditing(id)
    setResults([])
    setQ('')
    setFromUrl(false)
    setSearchErr('')
    setNameDraft(name ?? all.find((c) => c.id === id)?.name ?? '')
    setPlaylist(await api<Video[]>('GET', '/api/channels/' + id + '/videos').catch(() => []))
  }

  const createPlaylist = () => {
    if (isDraft) {
      setOpen(false)
      setFocusName(true)
      return
    }
    leaveCurrent()
    const used = all.map((c) => /^New playlist (\d+)$/.exec(c.name)).filter((m) => m).map((m) => +m![1])
    setOpen(false)
    setPop(null)
    setEditing(null)
    setIsDraft(true)
    setPlaylist([])
    setResults([])
    setQ('')
    setFromUrl(false)
    setSearchErr('')
    setNameDraft('New playlist ' + (used.length ? Math.max(...used) + 1 : 1))
    setFocusName(true)
  }

  // The draft becomes a real playlist when its first video is added.
  const ensureChannel = (): Promise<number> => {
    if (editing !== null) return Promise.resolve(editing)
    if (!creating.current) {
      creating.current = api<{ id: number }>('POST', '/api/channels', { name: nameDraft.trim() || 'New playlist' })
        .then(async ({ id }) => {
          setEditing(id)
          setIsDraft(false)
          await loadChannels()
          return id
        })
        .finally(() => { creating.current = null })
    }
    return creating.current
  }

  const pressUpdate = async () => {
    if (st.update) return api('POST', '/api/update/apply').catch(() => undefined)
    if (updCheck === 'busy') return
    setUpdCheck('busy')
    let next: 'none' | 'fail' | 'idle' = 'none'
    try {
      const r = await api<{ ready: boolean }>('POST', '/api/update/check')
      if (r.ready) next = 'idle'
    } catch {
      next = 'fail'
    }
    setUpdCheck(next)
    if (next !== 'idle') setTimeout(() => setUpdCheck('idle'), 2500)
  }

  const commitName = async () => {
    if (isDraft) {
      // Naming a fresh playlist is a good first search.
      const n = nameDraft.trim()
      if (n && !q.trim() && !results.length) {
        setQ(n)
        runSearch(n)
      }
      return
    }
    const c = all.find((x) => x.id === editing)
    const n = nameDraft.trim()
    if (!c) return
    if (!n || n === c.name) {
      setNameDraft(c.name)
      return
    }
    await api('PATCH', '/api/channels/' + c.id, { name: n })
    loadChannels()
  }

  const deleteEditing = async () => {
    if (isDraft) {
      setIsDraft(false)
      setNameDraft('')
      setPlaylist([])
      setResults([])
      return
    }
    const c = all.find((x) => x.id === editing)
    if (!c || !confirm('Delete "' + c.name + '"? The videos can be added again later.')) return
    await api('DELETE', '/api/channels/' + c.id)
    setPop(null)
    await loadChannels()
    setEditing(null)
  }

  const putOrder = (ch: number, vs: Video[]) =>
    api('PUT', '/api/channels/' + ch + '/order', { ids: vs.map((v) => v.id) })

  const addToPlaylist = async (v: Video, at?: number) => {
    if (inPlaylist.has(v.id)) return
    const before = playlist
    const next = [...playlist]
    next.splice(at ?? next.length, 0, v)
    setPlaylist(next)
    try {
      const ch = await ensureChannel()
      await api('POST', '/api/channels/' + ch + '/videos', { videos: [{ id: v.id, title: v.title, channel: v.channel, duration: v.duration }] })
      if (at !== undefined && at < next.length - 1) await putOrder(ch, next)
      loadChannels()
    } catch (e) {
      setPlaylist(before)
      setSearchErr((e as Error).message)
    }
  }

  const removeFromPlaylist = async (v: Video) => {
    if (editing === null) return
    const before = playlist
    setPlaylist(before.filter((p) => p.id !== v.id))
    try {
      await api('DELETE', '/api/channels/' + editing + '/videos/' + v.id)
      loadChannels()
    } catch (e) {
      setPlaylist(before)
      setSearchErr((e as Error).message)
    }
  }

  const moveInPlaylist = (id: string, at: number) => {
    if (editing === null) return
    const from = playlist.findIndex((v) => v.id === id)
    if (from < 0) return
    const next = [...playlist]
    const [m] = next.splice(from, 1)
    next.splice(at > from ? at - 1 : at, 0, m)
    setPlaylist(next)
    putOrder(editing, next).catch((e) => setSearchErr((e as Error).message))
  }

  const setIcon = async (v: Video) => {
    if (editing === null) return
    await api('PATCH', '/api/channels/' + editing, { icon: v.id })
    loadChannels()
  }

  const runSearch = async (override?: string) => {
    const text = (override ?? q).trim()
    if (!text) return
    setSearching(true)
    setSearchErr('')
    try {
      const isUrl = /^https?:\/\//.test(text)
      setResults(await api<SearchResult[]>('GET', (isUrl ? '/api/resolve?url=' : '/api/search?q=') + encodeURIComponent(text)))
      setFromUrl(isUrl)
    } catch (e) {
      setSearchErr((e as Error).message)
    }
    setSearching(false)
  }

  const addAll = async () => {
    const fresh = results.filter((r) => !inPlaylist.has(r.id))
    if (!fresh.length) return
    setSearching(true)
    try {
      const ch = await ensureChannel()
      await api('POST', '/api/channels/' + ch + '/videos', { videos: fresh.map((r) => ({ id: r.id, title: r.title, channel: r.channel, duration: r.duration })) })
      setPlaylist((p) => [...p, ...fresh])
      loadChannels()
    } catch (e) {
      setSearchErr((e as Error).message)
    }
    setSearching(false)
  }

  // ---- drag and drop (mouse) ----
  const startDrag = (e: React.DragEvent, video: Video, from: 'top' | 'bottom') => {
    e.dataTransfer.setData('text/plain', video.id)
    e.dataTransfer.effectAllowed = 'move'
    setDnd({ video, from })
  }

  const endDrag = () => {
    setDnd(null)
    setIns(null)
  }

  const onBottomOver = (e: React.DragEvent<HTMLDivElement>) => {
    if (!dnd) return
    e.preventDefault()
    const strip = e.currentTarget
    const sr = strip.getBoundingClientRect()
    const k = sr.width / strip.clientWidth
    const cards = [...strip.querySelectorAll<HTMLElement>('.card')]
    let at = cards.length
    for (let i = 0; i < cards.length; i++) {
      const r = cards[i].getBoundingClientRect()
      if (e.clientX < r.left + r.width / 2) { at = i; break }
    }
    let x = E.pad
    if (cards.length && at < cards.length) x = (cards[at].getBoundingClientRect().left - sr.left) / k + strip.scrollLeft - 8
    else if (cards.length) x = (cards[cards.length - 1].getBoundingClientRect().right - sr.left) / k + strip.scrollLeft + 5
    setIns({ at, x })
    if (e.clientX < sr.left + 50 * k) strip.scrollLeft -= 14
    else if (e.clientX > sr.right - 50 * k) strip.scrollLeft += 14
  }

  const onBottomDrop = (e: React.DragEvent) => {
    e.preventDefault()
    const at = ins ? ins.at : playlist.length
    if (dnd) {
      if (dnd.from === 'top') addToPlaylist(dnd.video, at)
      else moveInPlaylist(dnd.video.id, at)
    }
    endDrag()
  }

  const onTopOver = (e: React.DragEvent) => {
    if (dnd?.from === 'bottom') e.preventDefault()
  }

  const onTopDrop = (e: React.DragEvent) => {
    e.preventDefault()
    if (dnd?.from === 'bottom') removeFromPlaylist(dnd.video)
    endDrag()
  }

  const toggleMode = () => {
    setFlip(true)
    setTimeout(() => go(admin ? '/' : '/admin'), 380)
  }

  const iconOf = (c?: Channel) => (c && c.icon ? '/thumbs/' + c.icon + '.jpg' : '')
  const ringList = admin && open ? channels : others
  // An empty playlist has no icon yet: the button shows a ? until its first video arrives.
  const emptyCur = admin && (isDraft || (editing !== null && playlist.length === 0))
  const stageT = admin
    ? 'translate(-50%, calc(-50% + 40px)) scale(' + scale * 0.9 + ')'
    : 'translate(-50%,-50%) scale(' + scale + ')'
  const thumb = (v: Video) => (
    <img src={'/thumbs/' + v.id + '.jpg'} alt="" loading="lazy" decoding="async" draggable={false} onError={(e) => ((e.target as HTMLImageElement).src = 'https://i.ytimg.com/vi/' + v.id + '/mqdefault.jpg')} />
  )
  const hover = (v: Video | null) => ({
    onPointerEnter: (e: React.PointerEvent) => e.pointerType === 'mouse' && v && setHint({ text: v.title, on: true }),
    onPointerLeave: () => setHint((h) => ({ ...h, on: false })),
  })

  return (
    <div className="kid" ref={kidRef}>
      <div id="sky">
        <div className="sun">
          <svg viewBox="0 0 100 100">
            <g stroke="#ffb703" strokeWidth="7" strokeLinecap="round">
              {Array.from({ length: 12 }, (_, i) => (
                <line key={i} x1="50" y1="2" x2="50" y2="14" transform={'rotate(' + i * 30 + ' 50 50)'} />
              ))}
            </g>
            <circle cx="50" cy="50" r="30" fill="#ffd23f" stroke="#ffb703" strokeWidth="4" />
          </svg>
        </div>
        <div className="moon">
          <svg viewBox="0 0 100 100" width="100%" height="100%">
            <path d="M66 6A46 46 0 1 0 94 70 38 38 0 0 1 66 6Z" fill="#fff4b8" stroke="#ffe066" strokeWidth="3" />
            <circle cx="40" cy="54" r="3.5" fill="#6a5a1a" />
            <path d="M34 66q7 6 14 0" fill="none" stroke="#6a5a1a" strokeWidth="3" strokeLinecap="round" />
          </svg>
        </div>
        <div className="stars">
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

      {admin && (editing !== null || isDraft) && (
        <div className="editbar">
          <input
            ref={nameRef}
            className="nm"
            value={nameDraft}
            placeholder="Playlist name"
            onChange={(e) => setNameDraft(e.target.value)}
            onBlur={commitName}
            onKeyDown={(e) => e.key === 'Enter' && (e.target as HTMLInputElement).blur()}
          />
          <button className="round del" title="Delete playlist" onClick={deleteEditing}>
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6" /></svg>
          </button>
        </div>
      )}

      {admin && pop && (
        <div className="popout">
          <div className="ptitle" title={pop.title}>{pop.title}</div>
          <button className="pclose" title="Close" onClick={() => setPop(null)}>✕</button>
          <video key={pop.id} src={'/api/videos/' + pop.id + '/stream?q=480'} controls autoPlay playsInline />
        </div>
      )}

      <div id="stage" style={{ transform: stageT }}>
        <div
          className="dial"
          style={{ '--b': bright } as React.CSSProperties}
          onPointerDown={turnDial}
          onPointerMove={turnDial}
          onPointerUp={turnDial}
          onPointerCancel={turnDial}
        />
        <div className={'shell' + (open ? ' open' : '') + (dead ? ' dead' : '')}>
          <div
            className="bezel"
            style={{ left: 40 + (BOX.w - box.w) / 2, top: 40 + (BOX.h - box.h) / 2, width: box.w + 48, height: box.h + 48 }}
          >
            <div
              className={'screen' + (pressing ? ' pressing' : '')}
              ref={screenRef}
              style={{ width: box.w, height: box.h }}
              onPointerDown={onScreenDown}
              onPointerMove={onScreenMove}
              onPointerUp={onScreenUp}
              onPointerCancel={cancelPress}
              onPointerLeave={cancelPress}
            >
              {!admin && (
                <div
                  className={'vid' + (browse || zoomFrom ? ' card' : '')}
                  ref={vidBox}
                  style={{
                    transformOrigin: '0 0',
                    transform: browse
                      ? slot(scrollX.current)
                      : zoomFrom
                        ? 'translate(' + zoomFrom.x + 'px, ' + zoomFrom.y + 'px) scale(' + CARD_SCALE + ')'
                        : undefined,
                    transition: zoomFrom ? 'none' : undefined,
                  }}
                >
                  <div className={'tube' + (shut ? ' off' : '')}>
                    {st.video && (
                      <video
                        key={st.seq}
                        ref={vref}
                        src={'/api/videos/' + st.video + '/stream'}
                        autoPlay
                        playsInline
                        style={videoStyle(crop, box)}
                        onCanPlay={(e) => !st.paused && e.currentTarget.paused && e.currentTarget.play().catch(() => setBlocked(true))}
                        onPlaying={() => {
                          errors.current = 0
                          setTimeout(() => setTuning(false), Math.max(0, blipMin.current - (Date.now() - tuneStart.current)))
                        }}
                        onEnded={() => plays && send({ cmd: 'ended', seq: st.seq })}
                        onError={() => {
                          setFailed(true)
                        if (plays && ++errors.current <= 3) setTimeout(act.next, 1500)
                        }}
                      />
                    )}
                    <Preview id={st.video} show={loading && (slow || st.paused || blocked)} crop={crop} box={box} />
                  </div>
                </div>
              )}

              {!admin && browse && (
                <div className="strip" onScroll={onStripScroll} onPointerDown={armIdle} onClick={(e) => e.target === e.currentTarget && closeBrowse()}>
                  <div className="card current" onClick={closeBrowse} {...hover(browseCur)} />
                  {browseVids.map((v) => (
                    <div key={v.id} className="card" onClick={(e) => pickCard(v, e.currentTarget)} {...hover(v)}>
                      {thumb(v)}
                    </div>
                  ))}
                  <div className="endpad" />
                </div>
              )}

              {admin && (editing !== null || isDraft) && (
                <>
                  <div className={'cap' + (hint.on ? ' dim' : '')} style={{ top: E.topY - 24 }}>{results.length ? 'Search results' : 'Search below to find videos to add'}</div>
                  <div className="strip e" style={{ top: E.topY }} onDragOver={onTopOver} onDrop={onTopDrop}>
                    {results.map((v) => (
                      <div
                        key={v.id}
                        className={'card' + (inPlaylist.has(v.id) ? ' member' : '') + (pop?.id === v.id ? ' playing' : '')}
                        draggable
                        onDragStart={(e) => startDrag(e, v, 'top')}
                        onDragEnd={endDrag}
                        onClick={() => setPop(v)}
                        {...hover(v)}
                      >
                        {thumb(v)}
                        {!inPlaylist.has(v.id) && (
                          <button className="dot add" title="Add to playlist" onClick={(e) => { e.stopPropagation(); addToPlaylist(v) }}>+</button>
                        )}
                      </div>
                    ))}
                    <div className="endpad" />
                  </div>
                  <div className={'cap' + (hint.on ? ' dim' : '')} style={{ top: E.botY - 24 }}>In this playlist · {playlist.length}</div>
                  <div
                    className={'strip e drop' + (dnd ? ' live' : '')}
                    style={{ top: E.botY }}
                    onDragOver={onBottomOver}
                    onDrop={onBottomDrop}
                    onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setIns(null) }}
                  >
                    {playlist.map((v) => (
                      <div
                        key={v.id}
                        className={'card' + (pop?.id === v.id ? ' playing' : '')}
                        draggable
                        onDragStart={(e) => startDrag(e, v, 'bottom')}
                        onDragEnd={endDrag}
                        onClick={() => setPop(v)}
                        {...hover(v)}
                      >
                        {thumb(v)}
                        <button className="dot rm" title="Remove from playlist" onClick={(e) => { e.stopPropagation(); removeFromPlaylist(v) }}>✕</button>
                        <button className="dot icon" title="Use as the playlist icon" onClick={(e) => { e.stopPropagation(); setIcon(v) }}>★</button>
                      </div>
                    ))}
                    {ins && <div className="ins" style={{ left: ins.x }} />}
                    <div className="endpad" />
                  </div>
                  <div className="tvsearch">
                    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="#4a2c00" strokeWidth="3" strokeLinecap="round"><circle cx="10" cy="10" r="6.5" /><path d="M15 15l6 6" /></svg>
                    <input value={q} placeholder="Search YouTube or paste a link" onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && runSearch()} />
                    <button onClick={() => runSearch()} disabled={searching}>{searching ? <span className="spin" /> : 'Go'}</button>
                    {fromUrl && results.length > 1 && <button className="all" onClick={addAll} disabled={searching}>Add all {results.length}</button>}
                  </div>
                  <div className={'hint e' + (hint.on || searchErr ? ' on' : '')}>{searchErr || hint.text}</div>
                </>
              )}

              {!admin && browse && <div className={'hint' + (hint.on ? ' on' : '')}>{hint.text}</div>}
              {showPlay && (
                <div className={'power' + (st.video ? ' paused' : '')}>
                  {!loaded ? null : st.video || channels.length ? (
                    <span className="tri">
                      <svg width="70" height="70" viewBox="0 0 100 100"><path d="M28 12 L88 50 L28 88Z" fill="#fff8d6" stroke="#9a5d00" strokeWidth="10" strokeLinejoin="round" /></svg>
                    </span>
                  ) : (
                    <span>Nothing to watch yet. Parents: open /admin</span>
                  )}
                </div>
              )}
              {failed && !admin && (
                <div className="power paused"><span>This video can't be played. Trying the next one…</span></div>
              )}
              {setup && !setup.ready && (
                <div className="power setup">
                  <span>{setup.error ? 'Setup failed: ' + setup.error : 'Getting ready… ' + (setup.tool || '') + ' ' + setup.percent + '%'}</span>
                </div>
              )}
              {admin && loaded && editing === null && !isDraft && (
                <div className="power paused"><span>Open the circle menu and press + to make a playlist</span></div>
              )}
              {dead && <TestCard updating={!!st.updating} />}
            </div>
          </div>

          <button className={'btn back' + (admin ? ' off' : '')} onClick={() => { closeBrowse(); act.back() }}><Arrows fill="#f1fffd" stroke="#0c6b6b" /></button>
          <button className={'btn next' + (admin ? ' off' : '')} onClick={() => { closeBrowse(); act.next() }}><Arrows fill="#fff8d6" stroke="#9a5d00" /></button>
          <div
            className={'vol' + (admin ? ' off' : '')}
            ref={volRef}
            onPointerDown={(e) => {
              volDrag.current = true
              setFromX(e)
              try { e.currentTarget.setPointerCapture(e.pointerId) } catch { /* synthetic pointer */ }
            }}
            onPointerMove={(e) => volDrag.current && setFromX(e)}
            onPointerUp={() => (volDrag.current = false)}
            onPointerCancel={() => (volDrag.current = false)}
          >
            {COLS.map((c, i) => (
              <div key={i} className={'seg' + (i <= level ? ' on' : '')} style={{ '--col': c, height: 32 + i * (68 / 6) + '%' } as React.CSSProperties} />
            ))}
          </div>
          <div id="veil" onClick={() => setOpen(false)} />

          <div className="topctl">
            {(admin || (unlocked && !screen)) && (
              <button className={'switch' + (admin ? (flip ? ' down' : '') : (flip ? '' : ' down'))} title={admin ? 'Back to normal mode' : 'Edit mode'} onClick={toggleMode}>
                <b>EDIT</b>
                <span className="track">
                  <i className="slot" />
                  <i className="lever" />
                </span>
                <b>PLAY</b>
              </button>
            )}
            {admin && (
              <button
                className={'upd' + (st.updating || updCheck === 'busy' ? ' on' : st.update ? ' ready' : '')}
                title={st.update ? 'A new version is ready. Press to update.' : 'Check for a new version'}
                onClick={pressUpdate}
              >
                <b>{st.updating ? 'INSTALLING…' : st.update ? 'INSTALL UPDATE' : { idle: 'CHECK FOR UPDATES', busy: 'CHECKING…', none: 'UP TO DATE', fail: 'CHECK FAILED' }[updCheck]}</b>
                <i className="lamp" />
                <i className="knob" />
              </button>
            )}
          </div>

          <div className="panel">
            <div className="tweeter" />
            <div className="chwell" />
            <div>
              {ringList.map((c, n, all) => {
                const a = ((-126 + n * (360 / ringList.length)) * Math.PI) / 180
                return (
                  <div
                    key={c.id}
                    className="opt"
                    role="button"
                    title={admin ? c.name : undefined}
                    style={{ ...tint(c.id), '--x': Math.cos(a) * 190 + 'px', '--y': Math.sin(a) * 190 + 'px', '--s': optSize(all.length) + 'px', '--dl': n * 35 + 'ms' } as React.CSSProperties}
                    onClick={() => { if (admin) selectPlaylist(c.id, c.name); else { setOpen(false); act.channel(c.id) } }}
                  >
                    {iconOf(c) && <img src={iconOf(c)} alt="" />}
                  </div>
                )
              })}
            </div>
            <button
              className={'chbtn' + (admin && open ? ' plus' : emptyCur ? ' q' : '')}
              style={admin && (open || emptyCur) ? undefined : tint(curCh?.id ?? 0)}
              onClick={admin && open ? createPlaylist : toggleMenu}
            >
              {admin && open ? '+' : emptyCur ? '?' : iconOf(curCh) && <img src={iconOf(curCh)} alt="" />}
            </button>
            <div className="grille">
              <Logo spinning={loading || dead} />
            </div>
          </div>
        </div>
      </div>
      <div className="dim" style={{ opacity: (1 - bright) * 0.8 }} />
    </div>
  )
}
