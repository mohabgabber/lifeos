// Optional one-shot import from a computer with yt-dlp, ffmpeg and Node 22+.
// No public listener, browser cookies, saved credentials or server secrets.
import { execFile } from 'node:child_process'
import { createHash } from 'node:crypto'
import { createReadStream } from 'node:fs'
import { mkdtemp, readFile, readdir, stat, unlink, rmdir } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline/promises'
import { Writable } from 'node:stream'
import { promisify } from 'node:util'
import { pathToFileURL } from 'node:url'

const invoke = promisify(execFile)
const validVideo = /^[a-zA-Z0-9_-]{11}$/
const clean = (v, n = 120) =>
  Array.from(
    String(v || '')
      .replace(/[\p{Cc}\p{Cf}]/gu, ' ')
      .trim(),
  )
    .slice(0, n)
    .join('')
const hash = (b) => createHash('sha256').update(b).digest('hex')
const yt = [
  '--ignore-config',
  '--no-cache-dir',
  '--no-playlist',
  '--no-progress',
  '--quiet',
  '--no-warnings',
  '--js-runtimes',
  'node',
  '--no-remote-components',
  '--socket-timeout',
  '20',
  '--retries',
  '2',
]
const cmd = async (tool, args, cwd, timeout = 3600000) => {
  try {
    const { stdout } = await invoke(tool, args, {
      cwd,
      timeout,
      maxBuffer: 48 * 1024 * 1024,
      windowsHide: true,
    })
    return stdout
  } catch (e) {
    if (e.code === 'ENOENT') throw Error('Install ' + tool + ' and add it to PATH.')
    throw Error(
      tool === 'ffmpeg'
        ? 'Could not convert this recording.'
        : 'YouTube could not provide this item. Restricted and live videos are unsupported.',
    )
  }
}
export async function resolveLink(text) {
  const u = new URL(text.includes('://') ? text : 'https://' + text)
  if (
    !['http:', 'https:'].includes(u.protocol) ||
    u.username ||
    u.password ||
    u.port ||
    !['youtu.be', 'youtube.com', 'www.youtube.com', 'm.youtube.com', 'music.youtube.com'].includes(
      u.hostname,
    )
  )
    throw Error('Use a YouTube video or playlist link.')
  const list = u.searchParams.get('list')
  if (list) {
    if (!/^[A-Za-z0-9_-]{10,100}$/.test(list)) throw Error('Check the playlist ID.')
    const data = JSON.parse(
      await cmd(
        'yt-dlp',
        [
          ...yt,
          '--yes-playlist',
          '--flat-playlist',
          '--playlist-end',
          '5001',
          '--dump-single-json',
          '--',
          'https://www.youtube.com/playlist?list=' + list,
        ],
        undefined,
        360000,
      ),
    )
    if (!data.entries?.length || data.entries.length > 5000)
      throw Error('Choose a playlist with 1 to 5,000 entries.')
    const ids = [
      ...new Set(
        data.entries.map((x) => x?.id).filter((v) => typeof v === 'string' && validVideo.test(v)),
      ),
    ]
    if (!ids.length) throw Error('No videos available.')
    return { name: clean(data.title, 70) || 'YouTube playlist', ids }
  }
  const video =
    u.hostname === 'youtu.be'
      ? u.pathname.slice(1)
      : u.pathname === '/watch'
        ? u.searchParams.get('v')
        : u.pathname.match(/^\/(?:shorts|live|embed)\/([^/]+)\/?$/)?.[1]
  if (!video || !validVideo.test(video)) throw Error('Check the video link.')
  return { ids: [video] }
}

async function convert(folder, id, music, limit) {
  const format = music
    ? 'ba/b'
    : 'bv[vcodec^=avc1][ext=mp4]+ba[ext=m4a]/b[vcodec^=avc1][ext=mp4]/bv+ba/b'
  await cmd(
    'yt-dlp',
    [
      ...yt,
      '--match-filter',
      '!is_live & !is_upcoming',
      '--abort-on-unavailable-fragments',
      '-N',
      '4',
      '-f',
      format,
      '--write-info-json',
      '--no-simulate',
      '--max-filesize',
      String(limit),
      '-o',
      'source.%(ext)s',
      '--',
      'https://www.youtube.com/watch?v=' + id,
    ],
    folder,
  )
  const name = (await readdir(folder)).find((x) =>
    /^source\.(?:mp4|webm|mkv|m4a|opus|ogg|aac|mp3)$/.test(x),
  )
  if (!name) throw Error('No recording available within the file limit.')
  const data = JSON.parse(await readFile(join(folder, 'source.info.json'), 'utf8'))
  if (data.id !== id || data.is_live || data.has_drm) throw Error('Unsupported recording.')
  const title = clean((music && data.track) || data.title) || 'YouTube'
  const artist = clean(data.artist || data.channel || data.uploader)
  const out = join(folder, music ? 'audio.mp3' : 'video.mp4')
  const encode = music
    ? [
        '-vn',
        '-map',
        '0:a:0',
        '-c:a',
        'libmp3lame',
        '-q:a',
        '0',
        '-id3v2_version',
        '3',
        '-metadata',
        'artist=' + artist,
        '-metadata',
        'title=' + title,
      ]
    : [
        '-map',
        '0:v:0',
        '-map',
        '0:a:0?',
        '-c:v',
        /^avc1|^h264/.test(data.vcodec) ? 'copy' : 'libx264',
        '-c:a',
        'aac',
        '-movflags',
        '+faststart',
      ]
  await cmd(
    'ffmpeg',
    [
      '-v',
      'error',
      '-nostdin',
      '-protocol_whitelist',
      'file,pipe',
      '-i',
      name,
      '-map_metadata',
      '-1',
      '-map_chapters',
      '-1',
      '-sn',
      '-dn',
      ...encode,
      out,
    ],
    folder,
    5400000,
  )
  return { title, artist, out }
}

export async function upload(post, { title, artist, out }, music, limit) {
  const size = (await stat(out)).size
  if (size > limit) throw Error('This file exceeds your allowance.')
  const h = createHash('sha256')
  for await (const block of createReadStream(out)) h.update(block)
  const checksum = h.digest('hex')
  const start = await post('begin', {
    size,
    fingerprint: 'desktop/' + checksum,
    ...(music
      ? { name: title }
      : {
          purpose: 'video',
          metadata: { title, kind: 'Film', age: 18, cast: artist, tags: 'YouTube' },
        }),
  })
  if (start.chunkBytes !== 1048576 || start.received < 0 || start.received > size)
    throw Error('Unsupported upload protocol.')
  let offset = start.received
  if (offset < size)
    for await (const part of createReadStream(out, {
      highWaterMark: start.chunkBytes,
      start: offset,
    })) {
      const answer = await post('chunk', part, { 'X-Upload': start.id, 'X-Offset': String(offset) })
      offset += part.length
      if (answer.received !== offset || answer.sha256 !== hash(part))
        throw Error('Upload verification failed.')
    }
  const result = await post('finish', { id: start.id, checksum })
  if (result.duplicate) {
    await post(music ? 'cancel' : 'erase', {
      id: start.id,
      confirm: true,
      ...(music ? {} : { version: 1 }),
    })
    return result.duplicate
  }
  return result.id
}

export async function attach(post, id, music, playlist, position) {
  if (music) {
    const mix = { name: playlist.name, ids: [...new Set([...playlist.ids, id])] }
    const saved = await post('playlist', {
      mix,
      audience: 'private',
      id: playlist.id || '',
      version: playlist.version || 0,
    })
    Object.assign(playlist, { id: saved.id, version: saved.version, ids: mix.ids })
    return
  }
  let cursor = '',
    movie
  do {
    const page = await post('library', { cursor })
    movie = page.items.find((x) => x.id === id && x.owned)
    cursor = page.nextCursor
  } while (!movie && cursor)
  if (!movie) throw Error('Cannot find the uploaded video.')
  const label = playlist.name.replaceAll(',', '，')
  const p = movie.progress
  await post('progress', {
    id,
    progress: {
      ...p,
      playlists: [...new Set([...(p.playlists || []), label])],
      playlistOrder: { ...p.playlistOrder, [label]: position },
    },
  })
}

export function session(origin, app) {
  const target = new URL(origin)
  if (
    (target.protocol !== 'https:' &&
      !(target.protocol === 'http:' && target.hostname === 'localhost')) ||
    target.username ||
    target.password ||
    target.pathname !== '/' ||
    target.search ||
    target.hash
  )
    throw Error('Enter an HTTPS server origin.')
  let cookie = ''
  return async (op, body = {}, extra = {}) => {
    const route = ['login', 'logout'].includes(op) ? op : 'v1/' + app + '/' + op
    const binary = Buffer.isBuffer(body)
    const resp = await fetch(target.origin + '/api/' + route, {
      method: 'POST',
      redirect: 'error',
      signal: AbortSignal.timeout(90000),
      headers: {
        'User-Agent': 'LifeOS Desktop Import/1',
        'X-Ledger': '1',
        'X-Cinema-Scope': 'library',
        'Content-Type': binary ? 'application/octet-stream' : 'application/json',
        ...(cookie ? { Cookie: cookie } : {}),
        ...extra,
      },
      body: binary ? body : JSON.stringify(body),
    })
    const reply = await resp.json()
    if (!resp.ok)
      throw Object.assign(Error(clean(reply.error) || 'Request failed.'), { status: resp.status })
    if (op === 'login') {
      cookie = resp.headers
        .getSetCookie()
        .find((x) => x.startsWith('ledger='))
        ?.split(';')[0]
      if (!cookie) throw Error('No session returned.')
    }
    if (op === 'logout') cookie = ''
    return reply
  }
}
async function main() {
  if (!process.stdin.isTTY) throw Error('Use an interactive terminal.')
  let quiet = false
  const output = new Writable({
    write(chunk, _, cb) {
      if (!quiet) process.stdout.write(chunk)
      cb()
    },
  })
  const rl = createInterface({ input: process.stdin, terminal: true, output, historySize: 0 })
  const ask = async (label, secret = false) => {
    process.stdout.write(label + '  ')
    quiet = secret
    try {
      return await rl.question('')
    } finally {
      quiet = false
      if (secret) console.log()
    }
  }
  try {
    const host = process.env.LIFEOS_URL || (await ask('LifeOS HTTPS address'))
    const app = (await ask('Cinema or Music')).trim().toLowerCase()
    if (!['music', 'cinema'].includes(app)) throw Error('Choose Cinema or Music.')
    const music = app === 'music'
    const post = session(host, app)
    const text = (await ask('Link to a YouTube video or playlist you may download')).trim()
    const source = await resolveLink(text)
    console.log('Signing in to ' + new URL(host).origin + ' for ' + source.ids.length + ' item(s).')
    const email = await ask('Email')
    const password = await ask('LifeOS password', true)
    try {
      await post('login', { email, password })
    } catch (e) {
      if (e.status !== 428) throw e
      await post('login', { email, password, code: await ask('Authenticator code', true) })
    }
    try {
      const grant = await post('access')
      if (grant.restricted || (!music && grant.age !== 18))
        throw Error('This library does not allow imports.')
      if (grant.locked) await post('unlock', { pin: await ask('Library PIN', true) })
      const limit = Math.min(grant.quotaMB || 2048, music ? 1024 : 16384) * 1048576
      const mix = { name: source.name, ids: [] }
      let done = 0
      for (const [n, id] of source.ids.entries()) {
        const folder = await mkdtemp(join(tmpdir(), 'lifeos-'))
        try {
          console.log('Importing ' + (n + 1) + ' / ' + source.ids.length)
          let recording
          try {
            recording = await convert(folder, id, music, limit)
          } catch (e) {
            if (!source.name || e.message.startsWith('Install ')) throw e
            console.error(e.message)
            continue
          }
          const item = await upload(post, recording, music, limit)
          if (mix.name) await attach(post, item, music, mix, n + 1)
          done++
        } finally {
          for (const f of await readdir(folder, { withFileTypes: true }))
            if (f.isFile() || f.isSymbolicLink()) await unlink(join(folder, f.name))
          await rmdir(folder)
        }
      }
      console.log('Imported ' + done + ' / ' + source.ids.length + '. Refresh your library.')
      if (done !== source.ids.length) process.exitCode = 1
    } finally {
      await post('logout').catch(() =>
        console.error('Sign-out failed. Revoke the desktop session from your account.'),
      )
    }
  } finally {
    rl.close()
  }
}
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  main().catch((e) => {
    console.error(e.message)
    process.exitCode = 1
  })
