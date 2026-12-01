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

function Static({ active }: { active: boolean }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (!active) return
    const cv = ref.current!
    const cx = cv.getContext('2d')!
    const W = 160, H = 90
    const img = cx.createImageData(W, H)
    const t0 = performance.now()
    let raf = 0
    const frame = (t: number) => {
      const roll = (((t - t0) / 6) | 0) % H
      const d = img.data
      for (let y = 0; y < H; y++) {
        const band = (y + roll) % H < 7 ? 60 : 0
        for (let x = 0; x < W; x++) {
          const o = (y * W + x) * 4
          const v = Math.random() * 255 * (0.7 + 0.3 * Math.random()) + band
          d[o] = v; d[o + 1] = v; d[o + 2] = Math.min(255, v * 1.05); d[o + 3] = 255
        }
      }
      cx.putImageData(img, 0, 0)
      raf = requestAnimationFrame(frame)
    }
    raf = requestAnimationFrame(frame)
    return () => cancelAnimationFrame(raf)
  }, [active])
  return <canvas ref={ref} id="static" width={160} height={90} style={{ display: active ? 'block' : 'none' }} />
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
    document.addEventListener('touchmove', block, { passive: false })
    const clock = setInterval(() => setNight(isNight()), 5 * 60 * 1000)
    return () => {
      removeEventListener('resize', fit)
      evs.forEach((e) => removeEventListener(e, block))
      document.removeEventListener('touchmove', block)
      clearInterval(clock)
    }
  }, [])

  useEffect(() => {
    if (vref.current) vref.current.volume = (level + 1) / 7
  }, [level, vid])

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
    setCur(ch)
    setVid(id)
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
            <div className="screen">
              <div className="vid">
                {vid && (
                  <video
                    ref={vref}
                    src={`/api/videos/${vid}/stream`}
                    autoPlay
                    playsInline
                    onPlaying={() => {
                      errors.current = 0
                      setTimeout(() => setTuning(false), Math.max(0, 700 - (Date.now() - tuneStart.current)))
                    }}
                    onEnded={next}
                    onError={() => {
                      if (++errors.current <= 3) setTimeout(next, 1500)
                    }}
                  />
                )}
              </div>
              <Static active={tuning} />
              {!on && (
                <button className="power" onClick={powerOn}>
                  {!loaded ? null : channels.length ? (
                    <span className="tri">
                      <svg width="70" height="70" viewBox="0 0 100 100"><path d="M28 12 L88 50 L28 88Z" fill="#fff8d6" stroke="#9a5d00" strokeWidth="10" strokeLinejoin="round" /></svg>
                    </span>
                  ) : (
                    <span>Add some videos at /admin</span>
                  )}
                </button>
              )}
            </div>
          </div>

          <button className="btn back" onClick={back}><Arrows fill="#f1fffd" stroke="#0c6b6b" /></button>
          <button className="btn next" onClick={next}><Arrows fill="#fff8d6" stroke="#9a5d00" /></button>
          <div className="grille" />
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
                    style={{ ...tint(c.id), '--x': Math.cos(a) * 150 + 'px', '--y': Math.sin(a) * 150 + 'px', '--dl': n * 35 + 'ms' } as React.CSSProperties}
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
            <div
              className="vol"
              ref={volRef}
              onPointerDown={(e) => { drag.current = true; e.currentTarget.setPointerCapture(e.pointerId); setFromX(e) }}
              onPointerMove={(e) => drag.current && setFromX(e)}
              onPointerUp={() => (drag.current = false)}
              onPointerCancel={() => (drag.current = false)}
            >
              {COLS.map((c, i) => (
                <div key={i} className={'seg' + (i <= level ? ' on' : '')} style={{ '--col': c, height: 32 + i * (68 / 6) + '%' } as React.CSSProperties} />
              ))}
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
