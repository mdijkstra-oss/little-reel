import { RefObject, useEffect, useState } from 'react'
import { api } from './api'

// HTMLMediaElement.volume can only lower, and quiet videos need a boost: the video goes through a GainNode.
// The element is routed only while the AudioContext runs. A suspended context would silence it for good,
// so until then (a phone that may not autoplay sound) volume alone does what it can.

let ctx: AudioContext | null | undefined
const gains = new Map<string, Promise<number>>()

// gainOf asks the server once per video. The TV also calls it for the next video, so the gain is ready at the switch.
export function gainOf(id: string): Promise<number> {
  let p = gains.get(id)
  if (!p) {
    p = api<{ gain: number }>('GET', '/api/videos/' + id + '/loudness').then((l) => l.gain || 0)
    p.catch(() => gains.delete(id))
    gains.set(id, p)
  }
  return p
}
const routed = new WeakMap<HTMLMediaElement, GainNode>()

function audio(): AudioContext | null {
  if (ctx === undefined) {
    try {
      ctx = new AudioContext()
    } catch {
      ctx = null
    }
  }
  return ctx
}

function route(v: HTMLMediaElement, c: AudioContext): GainNode {
  let g = routed.get(v)
  if (!g) {
    g = c.createGain()
    g.gain.value = 0
    c.createMediaElementSource(v).connect(g).connect(c.destination)
    routed.set(v, g)
  }
  return g
}

// useVideoVolume plays the video at level (linear, 0..1) times its loudness-normalization gain from the server.
// It stays silent until the gain is known, for at most 3 s.
export function useVideoVolume(vref: RefObject<HTMLVideoElement | null>, video: string | null | undefined, seq: number | undefined, level: number) {
  const [gain, setGain] = useState<number | null>(null)
  const [running, setRunning] = useState(false)

  useEffect(() => {
    if (!video) return
    let stale = false
    setGain(null)
    const t = setTimeout(() => !stale && setGain((g) => g ?? 0), 3000)
    gainOf(video)
      .then((g) => !stale && setGain(g))
      .catch(() => !stale && setGain(0))
    return () => {
      stale = true
      clearTimeout(t)
    }
  }, [video])

  const hasVideo = !!video
  useEffect(() => {
    const c = hasVideo ? audio() : null
    if (!c) return
    const on = () => setRunning(c.state === 'running')
    const poke = () => c.state !== 'running' && c.resume().catch(() => {})
    on()
    poke()
    c.addEventListener('statechange', on)
    window.addEventListener('pointerdown', poke)
    return () => {
      c.removeEventListener('statechange', on)
      window.removeEventListener('pointerdown', poke)
    }
  }, [hasVideo])

  useEffect(() => {
    const v = vref.current
    if (!v) return
    v.muted = false
    const total = gain === null ? 0 : level * 10 ** (gain / 20)
    const c = audio()
    const g = c && running ? route(v, c) : routed.get(v)
    if (c && g) {
      v.volume = 1
      g.gain.setTargetAtTime(total, c.currentTime, 0.03)
    } else {
      v.volume = Math.min(1, total)
    }
  }, [level, seq, video, gain, running])
}
