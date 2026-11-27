/**
 * Global request activity for the top progress bar (#295). The Connect transport
 * reports every RPC; the bar only follows requests that start shortly after a
 * navigation, so background polling never flashes it.
 */
type Listener = () => void

let navigationStartedAt = 0
let tracked = 0
const listeners = new Set<Listener>()
const NAV_WINDOW_MS = 1500

function emit() {
  for (const listener of listeners) listener()
}

export const loadingBus = {
  subscribe(listener: Listener) {
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
    }
  },
  pending() {
    return tracked
  },
  markNavigation() {
    navigationStartedAt = Date.now()
  },
  /** Called by the transport; returns a `done` callback. */
  begin(): () => void {
    if (Date.now() - navigationStartedAt > NAV_WINDOW_MS) return () => {}
    tracked += 1
    emit()
    let finished = false
    return () => {
      if (finished) return
      finished = true
      tracked = Math.max(0, tracked - 1)
      emit()
    }
  },
}
