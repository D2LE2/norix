/** Says that the person started something, so lists that refresh on their own can look again now. */
const listeners = new Set<() => void>()

export const changes = {
  subscribe(listener: () => void) {
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
    }
  },
  emit() {
    for (const listener of listeners) listener()
  },
}
