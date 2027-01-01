import { readFileSync } from 'node:fs'

export function fieldGuide() {
  const read = (file) =>
    JSON.parse(readFileSync(new URL('../backend/internal/atlas/' + file, import.meta.url), 'utf8'))
  const { places } = read('guide.json')
  return {
    land: read('maps.json').land,
    sites: places.map(({ name, x, y, events }) => ({
      name,
      x,
      y,
      events: events.map(({ from, to, title, detail, approx }) => ({
        from,
        to,
        title,
        detail,
        approx: !!approx,
      })),
    })),
  }
}
