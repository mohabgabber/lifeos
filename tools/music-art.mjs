// Shared original sleeve designs. Run with node tools/music-art.mjs.
import { mkdirSync, writeFileSync } from 'node:fs'
const colors = [
  ['201058', '8661fb', 'fc94b9', 'fff2ad', 'e45596'],
  ['042630', '067884', '43efc1', 'feffe1', '048097'],
  ['571330', 'de383f', 'ffab47', 'fff5ce', 'e34234'],
  ['171149', '2658c3', '6ce4fb', 'fcfee8', '677ef7'],
  ['301341', 'bc3068', 'ff8bb2', 'f5efff', 'ee6f85'],
  ['112e2b', '318a76', 'c3e445', 'fffeed', '4fb19b'],
  ['280e50', '7133e3', 'd75beb', 'ffda95', '893c94'],
  ['2d1747', 'bd535e', 'fbba6a', 'ffffdf', '99337a'],
]
const layers = (n, fn) => Array.from({ length: n }, (_, i) => fn(i)).join('\n')
const gradient = (id, ...stops) =>
  '<linearGradient id="' +
  id +
  '" x1="0" y1="0" x2="0.23" y2="1">' +
  stops
    .map((c, i) => '<stop offset="' + i / (stops.length - 1) + '" stop-color="#' + c + '"/>')
    .join('') +
  '</linearGradient>'
function sleeve([night, mid, dawn, sun, edge], index) {
  const x = index % 2 ? 121 : 246
  const stars = layers(
    38,
    (i) =>
      '<circle cx="' +
      ((i * 173) % 400) +
      '" cy="' +
      ((i * i * 17 + 19) % 203) +
      '" r="' +
      (i % 6 === 0 ? 1.7 : 0.8) +
      '" fill="white" opacity="0.68"/>',
  )
  const orbit = layers(
    4,
    (i) =>
      '<circle cx="' +
      x +
      '" cy="160" r="' +
      (100 + i * 21) +
      '" stroke="#' +
      sun +
      '" stroke-width="1" fill="none" opacity="0.' +
      (4 - i) +
      '"/>',
  )
  const tides = layers(
    27,
    (i) =>
      '<path d="M-5 ' +
      (256 + i * 8) +
      ' C 149 ' +
      (349 + i * 4) +
      ' 197 ' +
      (171 + i * 10) +
      ' 430 ' +
      (239 + i * 9) +
      '" stroke="#' +
      dawn +
      '" stroke-width="1.2" fill="none" opacity="0.45"/>',
  )
  const waves =
    '<path fill="url(#hill)" d="M0 139 C105 157 91 224 216 217 S332 194 400 149 V400H0Z"/><path fill="url(#crest)" d="M0 254 C164 257 232 121 400 270 V400 H0Z"/><path fill="url(#hill)" d="M0 314 C196 356 324 151 400 220 V400H0Z"/>' +
    tides
  const rings = layers(
    29,
    (i) =>
      '<ellipse cx="' +
      (178 + i * 2) +
      '" cy="' +
      (100 + i * 7) +
      '" rx="' +
      (139 - i * 2) +
      '" ry="' +
      (69 + i * 2) +
      '" stroke="url(#disc)" stroke-width="3" fill="none"/>',
  )
  const pattern =
    index % 3 === 0
      ? waves
      : index % 3 === 1
        ? '<g transform="rotate(34 200 200)">' + rings + '</g>'
        : '<path fill="url(#hill)" d="M0 0 Q160 158 0 262Z"/><path fill="url(#crest)" d="M400 60Q300 252 0 258V400H400Z"/><path fill="url(#hill)" d="M0 175 Q184 356 400 230V400H0Z"/>' +
          tides
  return [
    '<svg xmlns="http://www.w3.org/2000/svg" width="400" height="400" viewBox="0 0 400 400">',
    '<defs>',
    gradient('sky', night, mid, dawn, night),
    gradient('hill', edge, night, '08081c'),
    gradient('crest', dawn, mid, night),
    gradient('disc', sun, dawn, edge),
    '</defs>',
    '<rect width="400" height="400" fill="url(#sky)"/>',
    stars,
    index % 3 === 1 ? '' : orbit,
    '<circle cx="' + x + '" cy="160" r="84" fill="url(#disc)"/>',
    pattern,
    '</svg>\n',
  ].join('\n')
}
for (const path of ['../mobile/assets/music/']) {
  const dir = new URL(path, import.meta.url)
  mkdirSync(dir, { recursive: true })
  colors.forEach((palette, i) => writeFileSync(new URL(i + '.svg', dir), sleeve(palette, i)))
}
