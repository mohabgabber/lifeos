import { fieldGuide } from './hobbyCurriculum.mjs'
import { readFileSync, writeFileSync, mkdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
process.chdir(fileURLToPath(new URL('../', import.meta.url)))
const morse = {}
const sequence = 'KMURESNAPTLWI.JZ=FOY,VG5/Q9H38B?427C1D60X'
const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.,?/=+-@!:;()'
const codes =
  '.- -... -.-. -.. . ..-. --. .... .. .--- -.- .-.. -- -. --- .--. --.- .-. ... - ..- ...- .-- -..- -.-- --.. ----- .---- ..--- ...-- ....- ..... -.... --... ---.. ----. .-.-.- --..-- ..--.. -..-. -...- .-.-. -....- .--.-. -.-.-- ---... -.-.-. -.--. -.--.-'.split(
    ' ',
  )
Array.from(chars).forEach((v, i) => (morse[v] = codes[i]))
const { words } = JSON.parse(readFileSync('mobile/assets/hobbies/data.json', 'utf8'))
const atlasPractice = fieldGuide()
const drills = [
  'Sequence',
  'Spatial recall',
  'Reaction',
  'Pattern',
  'Arithmetic',
  'Logic',
  'Estimation',
  'Speed reading',
  'Auditory recall',
  'Divided attention',
  'Memory palace',
  'Working memory',
]
const data =
  JSON.stringify({ morse, sequence, drills, words, atlasPractice }, null, 2) + '\n'
mkdirSync('mobile/assets/hobbies', { recursive: true })
writeFileSync('mobile/assets/hobbies/data.json', data)
