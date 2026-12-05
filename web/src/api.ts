export type Channel = { id: number; name: string; icon: string; count: number }
export type Video = { id: string; title: string; channel: string; duration: number }
export type SearchResult = Video & { thumb: string }
export type Status = { tool: string; percent: number; ready: boolean; error?: string; host?: string }

export async function api<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (r.status === 204) return undefined as T
  const j = await r.json().catch(() => ({}))
  if (!r.ok) throw new Error(j.error || r.statusText)
  return j as T
}
