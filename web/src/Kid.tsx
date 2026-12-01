import { useEffect, useMemo, useRef, useState } from 'react'
import './kid.css'
import { api, Channel, Video } from './api'

const COLS = ['#31d843', '#4be03a', '#8fe02e', '#d8e022', '#ffc41a', '#ff8a1a', '#ff3b2f']
const hue = (id: number) => (id * 67 + 20) % 360
const tint = (id: number) =>
  ({ '--c1': `hsl(${hue(id)} 85% 62%)`, '--c2': `hsl(${hue(id)} 80% 42%)` }) as React.CSSProperties

const isNight = () => {
  const q = new URLSearchParams(location.search).get('mode')
  const h = new Date().getHours()
  return q ? q === 'night' : h >= 18 || h < 7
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
  const [channels, setChannels] = useState<Channel[]>([])
  const [loaded, setLoaded] = useState(false)
  const [on, setOn] = useState(false)
  const [cur, setCur] = useState(0)
  const [vid, setVid] = useState('')
  const [tuning, setTuning] = useState(false)
  const [open, setOpen] = useState(false)
  const [level, setLevel] = useState(4)
  const [night, setNight] = useState(isNight)
  const [scale, setScale] = useState(1)
  const [crop, setCrop] = useState<Crop | null | undefined>(undefined)
  const [seq, setSeq] = useState(0)
  const [browse, setBrowse] = useState(false)
  const [browseVids, setBrowseVids] = useState<Video[]>([])
  const [zoomFrom, setZoomFrom] = useState<{ x: number; y: number } | null>(null)
  const [pressing, setPressing] = useState(false)
  const [paused, setPaused] = useState(false)
  const [hint, setHint] = useState({ text: '', on: false })
  const [browseCur, setBrowseCur] = useState<Video | null>(null)
  const scrollX = useRef(0)
  const scrollTimer = useRef(0)
  const idleTimer = useRef(0)
  const press = useRef<{ x: number; y: number; timer: number } | null>(null)
  const vidBox = useRef<HTMLDivElement>(null)
  const screenRef = useRef<HTMLDivElement>(null)
  const loading = !!vid && (tuning || crop === undefined)

  const hist = useRef<{ ch: number; id: string }[]>([])
  const recent = useRef(new Map<number, string[]>())
  const queued = useRef<{ ch: number; id: string } | null>(null)
  const cache = useRef(new Map<number, Video[]>())
  const tuneStart = useRef(0)
  const errors = useRef(0)
  const drag = useRef(false)
  const vref = useRef<HTMLVideoElement>(null)
  const volRef = useRef<HTMLDivElement>(null)

  const stars = useMemo(
    () => Array.from({ length: 34 }, () => ({
      left: Math.random() * 100, top: Math.random() * 80,
      s: 10 + Math.random() * 26, d: 1.2 + Math.random() * 2.5, dl: -Math.random() * 3,
    })),
    [],
  )

  const loadChannels = () =>
    api<Channel[]>('GET', '/api/channels')
      .then((cs) => setChannels(cs.filter((c) => c.count > 0)))
      .catch(() => {})
      .finally(() => setLoaded(true))

  useEffect(() => {
    loadChannels()
    const fit = () => setScale(Math.min(innerWidth / 1366, innerHeight / 768) * 1.05)
    fit()
    addEventListener('resize', fit)
    const block = (e: Event) => e.preventDefault()
    const evs = ['keydown', 'keyup', 'keypress', 'contextmenu', 'gesturestart', 'dblclick']
    evs.forEach((e) => addEventListener(e, block, { passive: false }))
    const blockTouch = (e: TouchEvent) => {
      if (!(e.target as Element | null)?.closest?.('.strip')) e.preventDefault()
    }
    document.addEventListener('touchmove', blockTouch, { passive: false })
    const clock = setInterval(() => setNight(isNight()), 5 * 60 * 1000)
    return () => {
      removeEventListener('resize', fit)
      evs.forEach((e) => removeEventListener(e, block))
      document.removeEventListener('touchmove', blockTouch)
      clearInterval(clock)
    }
  }, [])

  useEffect(() => {
    if (vref.current) vref.current.volume = (level + 1) / 7
  }, [level, vid, seq])

  useEffect(() => {
    if (!vid) return
    let stale = false
    setCrop(undefined)
    api<Crop>('GET', `/api/videos/${vid}/crop`)
      .then((c) => !stale && setCrop(c))
      .catch(() => !stale && setCrop(null))
    return () => { stale = true }
  }, [vid])

  const videosOf = async (ch: number, fresh = false) => {
    if (!fresh && cache.current.has(ch)) return cache.current.get(ch)!
    const vs = await api<Video[]>('GET', `/api/channels/${ch}/videos`)
    cache.current.set(ch, vs)
    return vs
  }

  const pickFrom = (ch: number, vs: Video[], not?: string) => {
    const rec = recent.current.get(ch) ?? []
    const avoid = new Set([...rec.slice(-Math.min(3, vs.length - 1)), ...(not ? [not] : [])])
    let pool = vs.filter((v) => !avoid.has(v.id))
    if (!pool.length) pool = vs.filter((v) => v.id !== not)
    if (!pool.length) pool = vs
    return pool[Math.floor(Math.random() * pool.length)].id
  }

  const play = async (ch: number, id: string, push = true) => {
    setBrowse(false)
    setOn(true)
    setPaused(false)
    setCur(ch)
    setVid(id)
    setSeq((s) => s + 1)
    setTuning(true)
    tuneStart.current = Date.now()
    if (push) {
      hist.current.push({ ch, id })
      if (hist.current.length > 30) hist.current.shift()
    }
    recent.current.set(ch, [...(recent.current.get(ch) ?? []), id].slice(-10))
    const vs = await videosOf(ch)
    if (vs.length > 1) {
      const nid = pickFrom(ch, vs, id)
      queued.current = { ch, id: nid }
      api('POST', `/api/videos/${nid}/prefetch`).catch(() => {})
    } else {
      queued.current = null
    }
  }

  const switchTo = async (ch: number) => {
    setOpen(false)
    const vs = await videosOf(ch, true)
    if (vs.length) play(ch, pickFrom(ch, vs))
  }

  const next = async () => {
    const q = queued.current
    if (q && q.ch === cur) return play(q.ch, q.id)
    const vs = await videosOf(cur)
    if (vs.length) play(cur, pickFrom(cur, vs, vid))
  }

  const back = () => {
    if (hist.current.length < 2) return
    hist.current.pop()
    const p = hist.current[hist.current.length - 1]
    play(p.ch, p.id, false)
  }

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
    const vs = await videosOf(cur)
    const i = vs.findIndex((v) => v.id === vid)
    setBrowseVids(i < 0 ? vs : [...vs.slice(i + 1), ...vs.slice(0, i)])
    setBrowseCur(i < 0 ? null : vs[i])
    setHint({ text: '', on: false })
    scrollX.current = 0
    setBrowse(true)
    armIdle()
  }

  const pickCard = (id: string, el: HTMLElement) => {
    const s = screenRef.current!.getBoundingClientRect()
    const c = el.getBoundingClientRect()
    const k = s.width / BOX.w
    resetVidBox()
    setZoomFrom({ x: (c.left - s.left) / k, y: (c.top - s.top) / k })
    play(cur, id)
    requestAnimationFrame(() => requestAnimationFrame(() => setZoomFrom(null)))
  }

  const onStripScroll = (e: React.UIEvent<HTMLDivElement>) => {
    scrollX.current = e.currentTarget.scrollLeft
    const v = vidBox.current
    if (!v) return
    v.style.transition = 'none'
    v.style.transform = `translate(${CARD.pad - scrollX.current}px, ${CARD_Y}px) scale(${CARD_SCALE})`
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
    if (browse) return
    if (on) setPressing(true)
    press.current = {
      x: e.clientX,
      y: e.clientY,
      timer: window.setTimeout(() => {
        if (on) { cancelPress(); openBrowse() }
      }, 600),
    }
  }

  // A short tap: start from the big button, otherwise pause or resume.
  const onScreenUp = () => {
    if (!press.current) return
    cancelPress()
    if (!on) return powerOn()
    const v = vref.current
    if (!v) return
    if (v.paused) v.play().catch(() => setPaused(true))
    else v.pause()
  }

  const onScreenMove = (e: React.PointerEvent) => {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 14) cancelPress()
  }

  const powerOn = () => {
    if (!channels.length) return
    setOn(true)
    switchTo(channels[0].id)
  }

  const toggleMenu = () => {
    if (!open) loadChannels()
    setOpen(!open)
  }

  const setFromX = (e: React.PointerEvent) => {
    const r = volRef.current!.getBoundingClientRect()
    setLevel(Math.max(0, Math.min(6, Math.floor(((e.clientX - r.left) / r.width) * 7))))
  }

  const curCh = channels.find((c) => c.id === cur) ?? channels[0]
  const others = channels.filter((c) => c.id !== curCh?.id)

  return (
    <div className={'kid' + (night ? ' night' : '')}>
      <div id="sky">
        <div className="day-only sun">
          <svg viewBox="0 0 100 100">
            <g stroke="#ffb703" strokeWidth="7" strokeLinecap="round">
              {Array.from({ length: 12 }, (_, i) => (
                <line key={i} x1="50" y1="2" x2="50" y2="14" transform={`rotate(${i * 30} 50 50)`} />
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

      <div id="stage" style={{ transform: `translate(-50%,-50%) scale(${scale})` }}>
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
                    ? `translate(${CARD.pad - scrollX.current}px, ${CARD_Y}px) scale(${CARD_SCALE})`
                    : zoomFrom
                      ? `translate(${zoomFrom.x}px, ${zoomFrom.y}px) scale(${CARD_SCALE})`
                      : undefined,
                  transition: zoomFrom ? 'none' : undefined,
                }}
              >
                {vid && (
                  <video
                    key={seq}
                    ref={vref}
                    src={`/api/videos/${vid}/stream`}
                    autoPlay
                    playsInline
                    style={videoStyle(crop)}
                    onCanPlay={(e) => e.currentTarget.play().catch(() => setPaused(true))}
                    onPlay={() => setPaused(false)}
                    onPause={(e) => !e.currentTarget.ended && setPaused(true)}
                    onPlaying={() => {
                      errors.current = 0
                      setTimeout(() => setTuning(false), Math.max(0, 300 - (Date.now() - tuneStart.current)))
                    }}
                    onEnded={next}
                    onError={() => {
                      if (++errors.current <= 3) setTimeout(next, 1500)
                    }}
                  />
                )}
                <Preview id={vid} loading={loading} />
              </div>
              {browse && (
                <div
                  className="strip"
                  onScroll={onStripScroll}
                  onPointerDown={armIdle}
                  onClick={(e) => e.target === e.currentTarget && closeBrowse()}
                >
                  <button
                    className="card current"
                    onClick={closeBrowse}
                    onPointerEnter={(e) => e.pointerType === 'mouse' && browseCur && setHint({ text: browseCur.title, on: true })}
                    onPointerLeave={() => setHint((h) => ({ ...h, on: false }))}
                  />
                  {browseVids.map((v) => (
                    <button
                      key={v.id}
                      className="card"
                      onClick={(e) => pickCard(v.id, e.currentTarget)}
                      onPointerEnter={(e) => e.pointerType === 'mouse' && setHint({ text: v.title, on: true })}
                      onPointerLeave={() => setHint((h) => ({ ...h, on: false }))}
                    >
                      <img src={`/thumbs/${v.id}.jpg`} alt="" loading="lazy" decoding="async" />
                    </button>
                  ))}
                  <div className="endpad" />
                </div>
              )}
              {browse && <div className={'hint' + (hint.on ? ' on' : '')}>{hint.text}</div>}
              {(!on || paused) && (
                <div className={'power' + (on ? ' paused' : '')}>
                  {!loaded ? null : channels.length || on ? (
                    <span className="tri">
                      <svg width="70" height="70" viewBox="0 0 100 100"><path d="M28 12 L88 50 L28 88Z" fill="#fff8d6" stroke="#9a5d00" strokeWidth="10" strokeLinejoin="round" /></svg>
                    </span>
                  ) : (
                    <span>Add some videos at /admin</span>
                  )}
                </div>
              )}
            </div>
          </div>

          <button className="btn back" onClick={() => { closeBrowse(); back() }}><Arrows fill="#f1fffd" stroke="#0c6b6b" /></button>
          <button className="btn next" onClick={() => { closeBrowse(); next() }}><Arrows fill="#fff8d6" stroke="#9a5d00" /></button>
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
              {others.map((c, n) => {
                const a = ((-126 + n * (360 / others.length)) * Math.PI) / 180
                return (
                  <button
                    key={c.id}
                    className="opt"
                    style={{ ...tint(c.id), '--x': Math.cos(a) * 165 + 'px', '--y': Math.sin(a) * 165 + 'px', '--dl': n * 35 + 'ms' } as React.CSSProperties}
                    onClick={() => switchTo(c.id)}
                  >
                    <img src={`/thumbs/${c.icon}.jpg`} alt="" />
                  </button>
                )
              })}
            </div>
            <button className="chbtn" style={curCh ? tint(curCh.id) : undefined} onClick={toggleMenu}>
              {curCh && <img src={`/thumbs/${curCh.icon}.jpg`} alt="" />}
            </button>
            <div className="grille">
              <Logo />
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
