// Run at repository root with @resvg/resvg-js available. Visual assets are
// checked in so mobile, Windows and web builds do not need the generator.
const fs = require('node:fs')
const { Resvg } = require('@resvg/resvg-js')
const write = fs.writeFileSync
const shapes = [
  ['M8 80V19L34 3V69Q20 73 8 80Z', '#b6ffe8', '#49dcb5', 0, 0, 31, 77],
  ['M8 78Q8 67 34 67H95L80 94H25Q8 94 8 78Z', '#00675e', '#72ffcd', 22, 65, 61, 92],
  ['M34 67C55 51 55 6 97 1C94 33 78 47 34 67Z', '#08bf98', '#85ffda', 36, 67, 93, 4],
]
// The front fold curls over the shaded foot.
shapes[0][0] = 'M8 78V19L34 3V67Q9 73 12 89Q8 85 8 78Z'
const ordered = [1, 0, 2]
const svg = (tile, small = false) =>
  '<svg xmlns="http://www.w3.org/2000/svg" viewBox="' +
  (tile ? '-18 -18 136 136' : '0 0 100 100') +
  '">' +
  (tile ? '<rect x="-18" y="-18" width="136" height="136" rx="32" fill="#08151a"/>' : '') +
  '<defs>' +
  shapes
    .map(
      ([, a, b, x, y, u, v], i) =>
        '<linearGradient id="g' +
        i +
        '" gradientUnits="userSpaceOnUse" x1="' +
        x +
        '" y1="' +
        y +
        '" x2="' +
        u +
        '" y2="' +
        v +
        '"><stop stop-color="' +
        a +
        '"/><stop offset="1" stop-color="' +
        b +
        '"/></linearGradient>',
    )
    .join('') +
  '</defs>' +
  ordered
    .map(
      (i) =>
        '<path fill="' + (small ? '#6ef5c9' : 'url(#g' + i + ')') + '" d="' + shapes[i][0] + '"/>',
    )
    .join('') +
  '</svg>\n'
const png = (width, tile = true) =>
  new Resvg(svg(tile, width <= 24), { fitTo: { mode: 'width', value: width } }).render().asPng()
write('portal/lifeos.svg', svg(true))
fs.mkdirSync('mobile/assets/brand', { recursive: true })
write('mobile/assets/brand/genesis.svg', svg(false))
const sizes = [16, 20, 24, 32, 40, 48, 64, 96, 128, 256]
const index = Buffer.alloc(6 + sizes.length * 16)
index.writeUInt16LE(1, 2)
index.writeUInt16LE(sizes.length, 4)
let start = index.length
const files = sizes.map((size, i) => {
  const bytes = png(size)
  const offset = 6 + 16 * i
  index[offset] = index[offset + 1] = size % 256
  index.writeUInt16LE(1, offset + 4)
  index.writeUInt16LE(32, offset + 6)
  index.writeUInt32LE(bytes.length, offset + 8)
  index.writeUInt32LE(start, offset + 12)
  start += bytes.length
  return bytes
})
write('mobile/windows/runner/resources/app_icon.ico', Buffer.concat([index, ...files]))
const android = 'mobile/android/app/src/main/res/'
for (const [name, mono, tile] of [
  ['drawable/lifeos_mark', false, false],
  ['drawable/lifeos_monochrome', true, false],
  ['mipmap-anydpi/lifeos_launcher', false, true],
]) {
  const dim = tile ? 48 : 108,
    viewport = tile ? 136 : 180,
    pad = (viewport - 100) / 2
  write(
    android + name + '.xml',
    `<vector xmlns:android="http://schemas.android.com/apk/res/android" xmlns:aapt="http://schemas.android.com/aapt"
    android:width="${dim}dp" android:height="${dim}dp"
    android:viewportWidth="${viewport}" android:viewportHeight="${viewport}">
    ${tile ? '<path android:fillColor="@color/lifeos_surface" android:pathData="M0,0H136V136H0Z" />' : ''}
    <group android:translateX="${pad}" android:translateY="${pad}">
        ${ordered
          .map((i) => {
            const [d, a, b, x, y, u, v] = shapes[i]
            if (mono || tile)
              return (
                '<path android:fillColor="' +
                (mono ? '#ffffff' : '#6ef5c9') +
                '" android:pathData="' +
                d +
                '"/>'
              )
            return (
              '<path android:pathData="' +
              d +
              '"><aapt:attr name="android:fillColor"><gradient android:type="linear" android:startX="' +
              x +
              '" android:startY="' +
              y +
              '" android:endX="' +
              u +
              '" android:endY="' +
              v +
              '" android:startColor="' +
              a +
              '" android:endColor="' +
              b +
              '"/></aapt:attr></path>'
            )
          })
          .join('\n        ')}
    </group>
</vector>
`.replace(/^ +$/gm, ''),
  )
}
