/** Without accents and in lower case, so "metricas" finds "Métricas". */
export function plain(text: string) {
  return text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
}

type Findable = { name: string; words?: string }

/**
 * What the search shows. Every written word has to be in the name or in the other words of the
 * place. In each group, and between groups, the names that start with the text go first.
 */
export function rank<P extends Findable, G extends { places: P[]; deep?: boolean }>(groups: G[], query: string): G[] {
  const text = plain(query.trim())
  if (!text) return groups.filter((group) => !group.deep && group.places.length > 0).map((group) => ({ ...group, places: group.places.slice(0, 5) }))
  const words = text.split(/\s+/)
  const distance = (place: P) => {
    const name = plain(place.name)
    return name.startsWith(text) ? 0 : name.includes(text) ? 1 : 2
  }
  return groups
    .map((group) => {
      const places = group.places
        .filter((place) => {
          const all = plain(`${place.name} ${place.words ?? ''}`)
          return words.every((word) => all.includes(word))
        })
        .sort((a, b) => distance(a) - distance(b))
        .slice(0, 6)
      return { ...group, places }
    })
    .filter((group) => group.places.length > 0)
    .sort((a, b) => distance(a.places[0]) - distance(b.places[0]))
}
