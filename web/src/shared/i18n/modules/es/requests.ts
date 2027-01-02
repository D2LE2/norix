import type { en } from '../requests'

export const es: Record<keyof typeof en, string> = {
  'requests.look': 'Para mirar',
  'requests.lookHint': 'Copia una pregunta y pégala en tu asistente.',
  'requests.change': 'Para cambiar algo',
  'requests.changeHint': 'Revisa cada acción antes de aceptarla en tu asistente.',
  'requests.changeNeeds': 'Solo con un asistente que pueda «Mirar y cambiar».',
  'requests.memory': '¿Qué app gasta más memoria?',
  'requests.broken': '¿Hay algo que no funcione?',
  'requests.why': '¿Por qué falla {name}?',
  'requests.logs': 'Enséñame los últimos registros de {name}',
  'requests.servers': '¿Responden todos mis servidores?',
  'requests.deploy': 'Vuelve a desplegar {name}',
  'requests.scale': 'Pon {name} en 3 réplicas',
  'requests.rollback': 'Vuelve a la versión anterior de {name}',
  'requests.sleep': 'Apaga {name} cuando nadie la visite',
  'requests.copy': 'Copiar: {text}',
  'requests.cannotCopy': 'Tu navegador no deja copiar a Norix. Selecciona el texto y cópialo.',
}
