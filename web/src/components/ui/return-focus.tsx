import { useRef, useState } from "react"

/** Runs when the dialog opens, before anything inside takes the focus. */
function Remember({ save }: { save: (item: Element | null) => void }) {
  useState(() => save(document.activeElement))
  return null
}

/**
 * Radix gives the focus back only to its own Trigger, and the panel opens its dialogs from any button.
 * Without this, the keyboard starts again from the top of the page (#320).
 */
export function useReturnFocus() {
  const opener = useRef<Element | null>(null)
  return {
    remember: <Remember save={(item) => { opener.current = item }} />,
    onCloseAutoFocus: (event: Event) => {
      const item = opener.current
      // The option of a menu is gone: the menu already gave the focus back to its button.
      if (!(item instanceof HTMLElement) || !item.isConnected || item === document.body) return
      event.preventDefault()
      item.focus()
    },
  }
}
