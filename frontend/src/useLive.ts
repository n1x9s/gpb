import {useEffect, useRef} from 'react'

// A signal never carries data. Re-fetch through the same authenticated API.
export function useLive(path: string, refresh: () => void) {
  const latest = useRef(refresh)
  latest.current = refresh
  useEffect(() => {
    if (typeof WebSocket === 'undefined') return
    let stopped = false, delay = 1000
    let socket: WebSocket | undefined
    let retry: number | undefined, debounce: number | undefined
    function update() {
      if (stopped || debounce !== undefined) return
      debounce = window.setTimeout(() => {
        debounce = undefined
        latest.current()
      }, 120)
    }
    function connect() {
      if (stopped) return
      const url = new URL(path, location.origin)
      url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:'
      socket = new WebSocket(url)
      socket.onmessage = event => {
        if (event.data === 'refresh') { delay = 1000; update() }
      }
      socket.onclose = () => {
        if (stopped) return
        retry = window.setTimeout(connect, delay)
        delay = Math.min(delay * 2, 15000)
      }
    }
    connect()
    window.addEventListener('focus', update)
    return () => {
      stopped = true
      window.removeEventListener('focus', update)
      clearTimeout(retry)
      clearTimeout(debounce)
      socket?.close()
    }
  }, [path])
}
