// Original 16-second loops for the Mind mixer. Run with Node and ffmpeg from the repo root.
import { mkdirSync, writeFileSync } from 'node:fs'
import { spawnSync } from 'node:child_process'
const rate = 32000,
  size = rate * 16,
  tau = 2 * Math.PI
let seed = 184457
const random = () => ((seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0) / 4294967296) * 2 - 1
const sine = (hz, time) => Math.sin(hz * time * tau)
const tracks = ['white', 'brown', 'pink', 'rain', 'ocean', 'piano']
const out = tracks.map(() => new Float32Array(size))
const pink = new Float32Array(12)
let brown = 0,
  low = 0,
  slow = 0,
  drop = 0,
  freq = 0,
  age = 0
const notes = [
  48, 55, 62, 64, 67, 64, 55, 62, 45, 52, 60, 64, 67, 60, 55, 57, 41, 48, 55, 60, 64, 60, 62, 55,
  43, 50, 55, 59, 62, 67, 64, 62,
]
for (let i = 0; i < size; i++) {
  const t = i / rate,
    w = random()
  brown = brown * 0.996 + w * 0.065
  low = low * 0.77 + w * 0.23
  slow = slow * 0.979 + w * 0.021
  const k = i + 1
  pink[Math.min(11, 31 - Math.clz32(k & -k))] = random()
  const p = (pink.reduce((a, b) => a + b, 0) + w) / 3.6
  if (random() > 0.9994) {
    freq = 470 + Math.abs(random()) * 1400
    drop = 0.16 + random() * 0.07
    age = 0
  }
  age += 1 / rate
  out[0][i] = w
  out[1][i] = brown
  out[2][i] = p
  out[3][i] = low * 0.32 + w * 0.14 + p * 0.095 + drop * sine(freq, age) * Math.exp(-110 * age)
  const swell = 0.58 + 0.24 * sine(0.125, t) + 0.14 * sine(0.1875, t)
  out[4][i] = (slow * 3.3 + low * 0.45 + p * 0.19) * swell + w * 0.18 * swell * swell
  for (let n = 0; n < notes.length; n++) {
    const a = (t + 16 - n * 0.5) % 16
    if (a > 4) continue
    const f = 440 * 2 ** ((notes[n] - 69) / 12)
    out[5][i] +=
      (sine(f, a) + 0.24 * sine(f * 2.001, a) + 0.09 * sine(f * 3.01, a)) *
      Math.exp(-a * 1.18) *
      (1 - Math.exp(-a * 100)) *
      (n % 8 === 0 ? 1 : 0.68)
  }
}
const dirs = ['mobile/assets/mind']
for (const d of dirs) mkdirSync(d, { recursive: true })
out.forEach((v, j) => {
  const rms = Math.sqrt(v.reduce((s, x) => s + x * x, 0) / size)
  for (let i = 0; i < size; i++)
    v[i] = Math.tanh((0.14 * v[i]) / rms) * Math.min(1, i / 128, (size - 1 - i) / 128)
  const proc = spawnSync(
    'ffmpeg',
    [
      '-hide_banner',
      '-loglevel',
      'error',
      '-f',
      'f32le',
      '-ar',
      String(rate),
      '-ac',
      '1',
      '-i',
      'pipe:0',
      '-codec:a',
      'libmp3lame',
      '-b:a',
      '64k',
      '-f',
      'mp3',
      'pipe:1',
    ],
    { input: Buffer.from(v.buffer) },
  )
  if (proc.status !== 0) throw Error(proc.stderr.toString())
  for (const d of dirs) writeFileSync(d + '/' + tracks[j] + '.mp3', proc.stdout)
})
