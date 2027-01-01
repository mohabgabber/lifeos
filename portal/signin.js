'use strict'
// Retire the old offline reader without touching saved data or other workers.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.getRegistration('/').then((registration) => {
    if (registration?.active?.scriptURL === location.origin + '/media-worker.js')
      return registration.unregister()
  }).catch(() => {})
}
const form = document.querySelector('form')
const title = form.querySelector('h1')
const error = form.querySelector('[role=alert]')
const submit = form.querySelector('[type=submit]')
const passkey = document.querySelector('#passkey')
const field = (name) => form.elements.namedItem(name)
let mode = 'login'
let ticket = ''
let token = ''

async function request(path, body) {
  const response = await fetch('/api/' + path, {
    method: body ? 'POST' : 'GET',
    headers: { 'Content-Type': 'application/json', 'X-Ledger': '1' },
    body: body ? JSON.stringify(body) : undefined,
    credentials: 'same-origin',
    cache: 'no-store',
    redirect: 'error',
  })
  if (!response.ok) throw response
  return response.json()
}

function add(name, text, type, before, autocomplete = 'off') {
  const label = document.createElement('label')
  label.textContent = text
  const input = document.createElement(type === 'select' ? 'select' : 'input')
  input.name = name
  if (type !== 'select') input.type = type
  input.id = name
  input.autocomplete = autocomplete
  input.required = true
  label.append(input)
  form.insertBefore(label, before)
  return input
}

function codeField() {
  const code =
    field('code') || add('code', 'Authenticator or recovery code', 'text', error, 'one-time-code')
  code.value = ''
  code.maxLength = 128
  code.focus()
}

const clip = /^\?clip=[a-f0-9-]{36}$/.test(location.search) ? location.search : ''
const enrollment = /^#daily-connect\/[a-f0-9-]{36}$/.test(location.hash)
  ? location.hash
  : ''
function finish() {
  form.reset()
  form.hidden = true
  history.replaceState({ signedIn: true }, '', '/' + (clip || enrollment))
  location.reload()
}

async function attempt(fn) {
  if (submit.disabled) return
  passkey.disabled = submit.disabled = true
  error.textContent = ''
  try {
    await fn()
  } catch (e) {
    if (e.status === 428) {
      if (field('code')) error.textContent = 'Check the code and try again.'
      codeField()
    } else if (e.status === 429) {
      const seconds = Number(e.headers.get('Retry-After'))
      error.textContent =
        seconds > 0
          ? 'Too many attempts. Try again in ' + Math.ceil(seconds / 60) + ' min.'
          : 'Too many attempts. Try again later.'
    } else {
      error.textContent =
        e.status === 401
          ? 'Email or password is incorrect.'
          : 'Could not complete this request. Try again.'
    }
  } finally {
    passkey.disabled = submit.disabled = false
  }
}

form.addEventListener('submit', (event) => {
  event.preventDefault()
  void attempt(async () => {
    const data = Object.fromEntries(new FormData(form))
    if (ticket) {
      await request('v1/security/passkeys/login/factor', {
        requestId: ticket,
        code: data.code,
      })
    } else if (mode === 'verify-email') {
      await request('v1/profile/email/confirm', { token })
      history.replaceState(null, '', '/')
      location.reload()
      return
    } else {
      if (data.confirmation && data.password !== data.confirmation) {
        error.textContent = 'Passwords must match.'
        return
      }
      if (mode === 'join') data.token = token
      if (mode === 'setup') data.timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone
      await request(mode, data)
    }
    finish()
  })
})

function decode(value) {
  return Uint8Array.from(atob(value.replaceAll('-', '+').replaceAll('_', '/')), (c) =>
    c.charCodeAt(0),
  )
}
function encode(buffer) {
  return btoa(String.fromCharCode(...new Uint8Array(buffer)))
    .replaceAll('+', '-')
    .replaceAll('/', '_')
    .replace(/=+$/, '')
}
passkey.addEventListener('click', () =>
  attempt(async () => {
    const base = 'v1/security/passkeys/login/'
    const { requestId, publicKey } = await request(base + 'start', {})
    publicKey.challenge = decode(publicKey.challenge)
    for (const key of publicKey.allowCredentials || []) key.id = decode(key.id)
    const result = await navigator.credentials.get({ publicKey })
    const auth = result.response
    const credential = result.toJSON
      ? result.toJSON()
      : {
          id: result.id,
          type: result.type,
          rawId: encode(result.rawId),
          clientExtensionResults: result.getClientExtensionResults(),
          response: {
            clientDataJSON: encode(auth.clientDataJSON),
            authenticatorData: encode(auth.authenticatorData),
            signature: encode(auth.signature),
            userHandle: auth.userHandle ? encode(auth.userHandle) : null,
          },
        }
    const response = await request(base + 'finish', { requestId, credential })
    if (response.ok) return finish()
    if (!response.needsCode || !response.requestId) throw new Error()
    ticket = response.requestId
    passkey.hidden = true
    field('email').parentElement.remove()
    field('password').parentElement.remove()
    codeField()
  }),
)

async function start() {
  const link = location.hash.match(/^#(join|verify-email)=([A-Za-z0-9_-]{43})$/)
  if (location.hash || location.search) history.replaceState(null, '', location.pathname)
  if (link) {
    try {
      await request('link', { mode: link[1], token: link[2] })
      mode = link[1]
      token = link[2]
    } catch {
      /* Invalid links expose only sign-in. */
    }
  }
  let state
  if (mode === 'login') {
    state = await request('status').catch(() => null)
    if (state?.authenticated) return finish()
    if (state?.fresh) mode = 'setup'
  }
  if (mode === 'login') {
    passkey.hidden =
      !window.isSecureContext || !window.PublicKeyCredential || !navigator.credentials
  } else {
    if (mode !== 'setup') field('email').parentElement.remove()
    if (mode === 'verify-email') {
      field('password').parentElement.remove()
      title.textContent = submit.textContent = 'Confirm email'
    } else {
      title.textContent = submit.textContent =
        mode === 'join' ? 'Accept invitation' : 'Create account'
      add('name', 'Full name', 'text', form.children[1], 'name')
      field('password').autocomplete = 'new-password'
      field('password').minLength = 12
      add('confirmation', 'Confirm password', 'password', error, 'new-password')
      if (mode === 'setup') {
        add('household', 'Household name', 'text', error)
        const currency = add('currency', 'Base currency', 'select', error)
        for (const code of state.currencies)
          currency.add(new Option(code, code, false, code === 'EGP'))
        if (state.setupKeyRequired)
          add('setupKey', 'Owner setup key', 'password', error, 'one-time-code')
      }
    }
    document.title = title.textContent
  }
  form.hidden = false
}
window.addEventListener('pageshow', (e) => {
  if (e.persisted) location.reload()
})
void start()
