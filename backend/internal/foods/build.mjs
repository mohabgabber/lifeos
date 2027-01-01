// Regenerate from the April 2018 SR Legacy CSV archive. See https://github.com/mohabgabber/lifeos/wiki/Health.
import { readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { gzipSync } from 'node:zlib'

function* rows(name) {
  const file = readFileSync(join(process.argv[2], (process.argv[3] || '') + name + '.csv'), 'utf8')
  const line = /(?:^|,)(?:"((?:[^"]|"")*)"|([^,\r\n]*))/g
  for (const raw of file.split(/\r?\n/).slice(1)) {
    if (raw) yield Array.from(raw.matchAll(line), (m) => (m[1] ?? m[2]).replaceAll('""', '"'))
  }
}
const res = new Map()
for (const [id, , name] of rows('food')) {
  if (name) res.set(id, { id, name })
}
const known = { 1003: 'protein', 1004: 'fat', 1005: 'carbs', 1008: 'kcal' }
for (const [, id, n, value] of rows('food_nutrient')) {
  if (known[n] && value !== '') res.get(id)[known[n]] = Number(value)
}
for (const [, id, , amount, , desc, mod, g] of rows('food_portion')) {
  const row = res.get(id)
  if (row.grams || !Number(g) || !mod || Number(g) > 1000) continue
  row.grams = Number(g)
  row.portion = [amount, desc, mod].filter(Boolean).join(' ')
}
const foods = [...res.values()].filter((v) =>
  ['protein', 'fat', 'carbs', 'kcal'].every((k) => Number.isFinite(v[k])),
)
if (foods.length < 6500) throw Error('Incomplete catalog')
console.log(foods.length + ' complete food records')
writeFileSync(
  new URL('./sr2018.json.gz', import.meta.url),
  gzipSync(JSON.stringify(foods), { level: 9 }),
)
