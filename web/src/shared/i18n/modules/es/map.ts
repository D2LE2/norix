import type { en } from '../map'

export const es: Record<keyof typeof en, string> = {
  'map.view': 'Vista',
  'map.list': 'Lista',
  'map.map': 'Mapa',
  'map.apps': 'Apps',
  'map.domains': 'Dominios',
  'map.databases': 'Bases de datos',
  'map.noDomains': 'Ninguno.',
  'map.addDomain': 'Añadir un dominio',
  'map.none': 'Ninguna',
  'map.noDomain': 'Sin dominio',
  'map.noVisits': 'No recibe visitas',
  'map.job': 'Tarea programada',
  'map.unused': 'Ninguna app la usa',
  'map.usedBy': 'La usan: {names}',
  'map.opens': 'Dominios: {names}',
  'map.uses': 'Bases de datos: {names}',
  'map.goesTo': 'Abre {name}',
  'map.legend': 'Una línea une una app y una base de datos cuando la app guarda su dirección en una variable.',
  'map.legendBroken': 'La línea discontinua es un dominio que no abre.',
}
