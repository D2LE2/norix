/** i18n keys for the "platform" area (EN + ES). Keys must be prefixed: see web/design/NORIX_UI.md §5. */
export const en = {
  'platform.sandboxes.subtitle': 'Containers that live for a short time, with limits for memory, processor and network',
  'platform.sandboxes.warning': 'Experimental. A sandbox shares the kernel of the server: do not use it for code that you do not trust.',
} as const

export const es: Record<keyof typeof en, string> = {
  'platform.sandboxes.subtitle': 'Contenedores que viven poco tiempo, con límites de memoria, procesador y red',
  'platform.sandboxes.warning': 'Experimental. Un sandbox comparte el kernel del servidor: no lo uses para código en el que no confías.',
}
