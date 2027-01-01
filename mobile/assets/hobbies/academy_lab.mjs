// Shared by the Academy web application and its network-disabled native webview.
// No interpreter with access to host objects. Course input is always data.
const { abs, max, min, log, exp, sqrt, cos, PI, pow } = Math
const range = (n, fn) => Array.from({ length: n }, (_, i) => fn(i))
const sum = (a) => a.reduce((x, y) => x + y, 0)
const mean = (a) => sum(a) / a.length
const pdf = (x) => exp((-x * x) / 2) / sqrt(2 * PI)
function normal(x) {
  const t = 1 / (1 + 0.2316419 * abs(x))
  const tail =
    pdf(x) *
    t *
    (0.31938153 + t * (-0.356563782 + t * (1.781477937 + t * (-1.821255978 + 1.330274429 * t))))
  return x < 0 ? tail : 1 - tail
}
function check(ok, message) {
  if (!ok) throw new Error(message)
}
function finite(n) {
  check(Number.isFinite(n), 'The calculation is undefined. Check divisors, roots and ranges.')
  return n
}
function irr(values) {
  check(
    values[0] < 0 && values.slice(1).every((x) => x >= 0),
    'IRR requires an initial outflow followed by nonnegative cash flows.',
  )
  let lo = -0.999,
    hi = 100
  const npv = (rate) => sum(values.map((v, i) => v / (1 + rate) ** i))
  check(npv(lo) > 0 && npv(hi) < 0, 'No IRR in range.')
  for (let i = 0; i < 70; i++) {
    const m = (lo + hi) / 2
    if (npv(m) > 0) lo = m
    else hi = m
  }
  return (lo + hi) / 2
}
const oneArg = new Map(
  Object.entries({
    sqrt,
    log,
    ln: log,
    abs,
    exp,
    sin: Math.sin,
    cos,
    cdf: normal,
    pdf,
    'stats.norm.cdf': normal,
    'stats.norm.pdf': pdf,
    'scipy.stats.norm.cdf': normal,
    'scipy.stats.norm.pdf': pdf,
  }),
)
const funcs = new Map(
  Object.entries({
    mean,
    average: mean,
    sum,
    max: (a) => max(...a),
    min: (a) => min(...a),
    std: (a) => {
      const m = mean(a)
      return sqrt(mean(a.map((x) => (x - m) ** 2)))
    },
    array: (a) => a,
    'pd.series': (a) => a,
    'pandas.series': (a) => a,
    irr,
    npv: ([r, ...a]) => sum(a.map((v, i) => v / (1 + r) ** (i + 1))),
    pv: ([r, n, p, f = 0]) => -(f + p * (r ? ((1 + r) ** n - 1) / r : n)) / (1 + r) ** n,
    fv: ([r, n, p, v = 0]) => -v * (1 + r) ** n - p * (r ? ((1 + r) ** n - 1) / r : n),
    pmt: ([r, n, v, f = 0]) => -(v * (1 + r) ** n + f) / (r ? ((1 + r) ** n - 1) / r : n),
    linspace: ([a, b, n = 50]) => {
      check(Number.isInteger(n) && n >= 2 && n <= 256, 'Use 2 to 256 samples.')
      return range(n, (i) => a + ((b - a) * i) / (n - 1))
    },
  }),
)
const binaryOps = {
  '+': (x, y) => x + y,
  '-': (x, y) => x - y,
  '*': (x, y) => x * y,
  '/': (x, y) => x / y,
  '^': pow,
}
function mapValues(a, b, f) {
  if (!Array.isArray(a) && !Array.isArray(b)) return finite(f(a, b))
  const n = Array.isArray(a) ? a.length : b.length
  check(!Array.isArray(b) || b.length === n, 'Series must have equal length.')
  return range(n, (i) => finite(f(Array.isArray(a) ? a[i] : a, Array.isArray(b) ? b[i] : b)))
}
// Bounded recursive descent for numbers, named variables, vectors and spreadsheet references.
export function expression(source, resolve = () => undefined) {
  check(source.length <= 1024, 'Use at most 1,024 characters per formula.')
  const tokens =
    source
      .toLowerCase()
      .replaceAll('**', '^')
      .replaceAll('×', '*')
      .replaceAll('÷', '/')
      .replaceAll('−', '-')
      .match(/(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?|[a-z_][a-z0-9_.]*|\S/g) || []
  check(tokens.length <= 192, 'Split this formula into smaller steps.')
  let p = 0
  function take(c) {
    if (tokens[p] !== c) return false
    p++
    return true
  }
  function expect(c) {
    check(take(c), 'Expected ' + c + '.')
  }
  function parse(level = 1, depth = 0) {
    check(depth <= 24, 'Formula nested too deeply.')
    const inner = (priority = 1) => parse(priority, depth + 1)
    let a
    if (take('(')) {
      a = inner()
      expect(')')
    } else if (take('-')) a = mapValues(-1, inner(3), binaryOps['*'])
    else if (take('+')) a = inner(3)
    else {
      const name = tokens[p++]
      check(name, 'Expected a number or variable.')
      if (Number.isFinite(Number(name))) a = Number(name)
      else if (name === 'pi' || name === 'np.pi') a = PI
      else if (name === '[' || take('(')) {
        let args = []
        do {
          const next = inner()
          if (Array.isArray(next)) args.push(...next)
          else args.push(next)
          check(args.length <= 256, 'Use up to 256 numbers.')
        } while (take(','))
        expect(name === '[' ? ']' : ')')
        const id = name === '[' ? 'array' : name.replace(/^(np|numpy|math)\./, '')
        if (oneArg.has(id)) {
          const f = oneArg.get(id)
          a = args.length === 1 ? finite(f(args[0])) : args.map((x) => finite(f(x)))
        } else {
          check(funcs.has(id), 'Unsupported function ' + name + '.')
          if (['fv', 'pv', 'pmt'].includes(id))
            check(
              args.length === 3 || args.length === 4,
              'Use rate, periods, amount and optional final value.',
            )
          if (id === 'npv') check(args.length >= 2, 'NPV needs a rate and cash flows.')
          a = funcs.get(id)(args)
        }
      } else {
        a = resolve(name)
        check(a !== undefined, 'Define ' + name + ' first.')
      }
    }
    while (p < tokens.length) {
      const op = tokens[p]
      const pri = op === '^' ? 3 : op === '*' || op === '/' ? 2 : op === '+' || op === '-' ? 1 : 0
      if (pri < level) break
      p++
      a = mapValues(a, inner(op === '^' ? pri : pri + 1), binaryOps[op])
    }
    return Array.isArray(a) ? a.map(finite) : finite(a)
  }
  const answer = parse()
  check(p === tokens.length, 'Unexpected token ' + tokens[p] + '.')
  return answer
}
const fmt = (n) =>
  Array.isArray(n)
    ? n.slice(0, 8).map(fmt).join(', ') + (n.length > 8 ? ' …' : '')
    : Number(n.toPrecision(6)).toLocaleString('en-US', { maximumSignificantDigits: 6 })
export function notebook(source) {
  const vars = new Map(),
    steps = []
  let plot = []
  const lines = source.split('\n')
  check(lines.length <= 150, 'Run up to 150 lines at a time.')
  const calc = (s) => expression(s, (k) => vars.get(k))
  lines.forEach((raw, index) => {
    const line = raw.split('#')[0].trim()
    if (
      !line ||
      /^import (numpy|pandas|math|scipy|matplotlib\.pyplot)( as \w+)?$|^from scipy import stats$|^plt.show\(\)$/.test(
        line,
      )
    )
      return
    try {
      const assertion = line.match(/^assert (.+?)\s*==\s*(.+)$/)
      if (assertion) {
        const a = calc(assertion[1]),
          b = calc(assertion[2])
        check(
          abs(a - b) <= 1e-6 * max(1, abs(b)),
          'Check failed. Expected ' + fmt(b) + ' and got ' + fmt(a) + '.',
        )
        steps.push('✓ ' + line.slice(7))
        return
      }
      const m = line.match(/^(?:(?:plt\.)?(plot|print)\((.*)\)|([a-z_]\w*)\s*=\s*(.*))$/i)
      const value = calc(m ? (m[2] ?? m[4]) : line)
      if (m?.[3]) vars.set(m[3].toLowerCase(), value)
      if (m?.[1] === 'plot') {
        check(Array.isArray(value), 'Plot needs a series.')
        plot = value
      }
      steps.push((m?.[3] ?? 'Out') + ' = ' + fmt(value))
    } catch (e) {
      throw new Error('Line ' + (index + 1) + ' · ' + e.message)
    }
  })
  return { steps, plot }
}
export function readNotebook(json) {
  const file = JSON.parse(json)
  check(Array.isArray(file.cells), 'Expected a Jupyter notebook.')
  return file.cells
    .filter((cell) => cell.cell_type === 'code')
    .map(({ source }) => (Array.isArray(source) ? source.join('') : String(source)))
    .join('\n\n')
}
export function sheet(cells) {
  const values = new Map(),
    seen = new Set()
  function get(id) {
    if (values.has(id)) return values.get(id)
    check(!seen.has(id), 'Circular reference at ' + id.toUpperCase() + '.')
    const raw = cells[id]?.trim()
    check(raw, 'Enter a number in ' + id.toUpperCase() + '.')
    check(seen.size <= 48, 'Use shorter chains of references.')
    seen.add(id)
    const v = raw.startsWith('=')
      ? expression(
          raw.slice(1).replace(/([a-h])([1-9]\d?):([a-h])([1-9]\d?)/gi, (_, a, b, c, d) => {
            check(a.toLowerCase() === c.toLowerCase() && +b <= +d, 'Choose a vertical cell range.')
            return range(d - b + 1, (i) => a + (+b + i)).join(',')
          }),
          get,
        )
      : Number(raw)
    check(Number.isFinite(v), 'Check ' + id.toUpperCase() + '. Enter one number or formula.')
    seen.delete(id)
    values.set(id, v)
    return v
  }
  for (const [key, value] of Object.entries(cells)) if (value.trim()) get(key)
  return values
}
// Minimal OpenXML workbook. ZIP entries are stored verbatim; all names are fixed.
// Formulas are exported only if parsed by the lab and portable to Excel.
function zipBase64(entries) {
  const output = [],
    directory = []
  const u16 = (n) => [n & 255, (n >>> 8) & 255]
  const u32 = (n) => [...u16(n), ...u16(n >>> 16)]
  const encoder = new TextEncoder()
  for (const [key, xml] of Object.entries(entries)) {
    const data = encoder.encode(xml),
      name = encoder.encode(key)
    let crc = -1
    for (const byte of data) {
      crc ^= byte
      for (let k = 0; k < 8; k++) crc = (crc >>> 1) ^ (crc & 1 ? 0xedb88320 : 0)
    }
    const common = [
      ...u16(20),
      ...u16(0),
      ...u16(0),
      ...u16(0),
      ...u16(33),
      ...u32(~crc),
      ...u32(data.length),
      ...u32(data.length),
      ...u16(name.length),
      ...u16(0),
    ]
    directory.push(
      ...u32(0x02014b50),
      ...u16(20),
      ...common,
      ...u16(0),
      ...u16(0),
      ...u16(0),
      ...u32(0),
      ...u32(output.length),
      ...name,
    )
    output.push(...u32(0x04034b50), ...common, ...name)
    for (const byte of data) output.push(byte)
  }
  const count = Object.keys(entries).length
  output.push(
    ...directory,
    ...u32(0x06054b50),
    ...u32(0),
    ...u16(count),
    ...u16(count),
    ...u32(directory.length),
    ...u32(output.length),
    ...u16(0),
  )
  let binary = ''
  for (let i = 0; i < output.length; i += 8192)
    binary += String.fromCharCode(...output.slice(i, i + 8192))
  return btoa(binary)
}
const excelFunctions = new Set([
  'NPV',
  'PMT',
  'IRR',
  'PV',
  'FV',
  'SUM',
  'AVERAGE',
  'MIN',
  'MAX',
  'ABS',
  'SQRT',
  'SIN',
  'COS',
  'EXP',
  'LN',
])
function portableFormula(raw) {
  const text = raw.trim().slice(1).toUpperCase()
  if (!raw.trim().startsWith('=') || !/^[0-9A-Z+*/(),. :\-]+$/.test(text) || text.includes('**'))
    return ''
  if (
    [...text.matchAll(/[A-Z]+[0-9]*/g)].some(
      ([s]) => !excelFunctions.has(s) && !/^[A-H][1-9][0-9]?$/.test(s),
    )
  )
    return ''
  return '<f>' + text + '</f>'
}
export function excel(cells) {
  const values = sheet(cells)
  const rows = range(99, (i) => {
    const contents = [...'abcdefgh']
      .map((c) => {
        const key = c + (i + 1)
        if (!values.has(key)) return ''
        return (
          '<c r="' +
          key.toUpperCase() +
          '">' +
          portableFormula(cells[key]) +
          '<v>' +
          values.get(key) +
          '</v></c>'
        )
      })
      .join('')
    return contents ? '<row r="' + (i + 1) + '">' + contents + '</row>' : ''
  }).join('')
  const base = 'http://schemas.openxmlformats.org/'
  const rel = base + 'officeDocument/2006/relationships'
  const main = base + 'spreadsheetml/2006/main'
  const link = (target, type) =>
    '<Relationships xmlns="' +
    base +
    'package/2006/relationships"><Relationship Id="rId1" Type="' +
    rel +
    '/' +
    type +
    '" Target="' +
    target +
    '"/></Relationships>'
  return zipBase64({
    '[Content_Types].xml':
      '<Types xmlns="' +
      base +
      'package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>',
    '_rels/.rels': link('xl/workbook.xml', 'officeDocument'),
    'xl/workbook.xml':
      '<workbook xmlns="' +
      main +
      '" xmlns:r="' +
      rel +
      '"><sheets><sheet name="Lab" sheetId="1" r:id="rId1"/></sheets></workbook>',
    'xl/_rels/workbook.xml.rels': link('worksheets/sheet1.xml', 'worksheet'),
    'xl/worksheets/sheet1.xml':
      '<worksheet xmlns="' +
      main +
      '"><cols><col min="1" max="8" width="18" customWidth="1"/></cols><sheetData>' +
      rows +
      '</sheetData></worksheet>',
  })
}
export function verifyCells(cells, checks, tolerance = 0.0001) {
  const values = sheet(cells)
  return Object.entries(checks).map(([ref, expected]) => {
    check(
      /^[a-h][1-9]\d?$/i.test(ref) && Number.isFinite(expected),
      'Expected a cell reference and numeric target.',
    )
    const actual = values.get(ref.toLowerCase())
    return {
      ref: ref.toUpperCase(),
      correct: actual !== undefined && abs(actual - expected) <= tolerance,
    }
  })
}

function randomNormal(seed) {
  let state = seed | 0
  const rand = () => ((state = (Math.imul(1664525, state) + 1013904223) >>> 0) + 0.5) / 4294967296
  return () => sqrt(-2 * log(rand())) * cos(2 * PI * rand())
}
function option(s, k, t, r, v) {
  check(s > 0 && k > 0 && t > 0 && v > 0, 'Use positive prices, time and volatility.')
  const a = v * sqrt(t),
    d1 = (log(s / k) + (r + (v * v) / 2) * t) / a,
    d2 = d1 - a,
    pv = k * exp(-r * t)
  const call = s * normal(d1) - pv * normal(d2)
  return {
    Call: call,
    Put: call + pv - s,
    Delta: normal(d1),
    Gamma: pdf(d1) / (s * a),
    'Vega / 1%': (s * pdf(d1) * sqrt(t)) / 100,
    'Theta / day': ((-s * pdf(d1) * v) / (2 * sqrt(t)) - r * pv * normal(d2)) / 365,
    'Rho / 1%': (t * pv * normal(d2)) / 100,
  }
}
const params = ['Spot', 'Strike', 'Years', 'Rate %', 'Volatility %']
const curve = (f) => range(81, (i) => f(i / 80))
const model = (title, labels, defaults, lesson, axis, compute) => ({
  title,
  labels,
  defaults,
  lesson,
  axis,
  compute,
})
export const models = [
  model(
    'Black–Scholes · call Greeks',
    params,
    [100, 100, 1, 5, 20],
    'European options without dividends. Discount the strike at the risk-free rate, then C = S Φ(d₁) − K exp(−rT) Φ(d₂). Delta measures the slope of the curve. Try doubling volatility.',
    'Call price · spot from 50% to 150%',
    (s, k, t, r, v) => [
      option(s, k, t, r / 100, v / 100),
      curve((x) => option(s * (x + 0.5), k, t, r / 100, v / 100).Call),
    ],
  ),
  model(
    'Monte Carlo · European call',
    [...params, 'Seed'],
    [100, 100, 1, 5, 20, 42],
    'Draw 2,048 standard normal shocks Z. Simulate S(T) = S exp((r − σ²/2)T + σ√T Z). Discount positive payoffs and update their running average. Change the seed to see sampling error.',
    'Running price estimate · paths 1–2,048',
    (s, k, t, r, v, seed) => {
      r /= 100
      v /= 100
      const exact = option(s, k, t, r, v).Call,
        z = randomNormal(seed)
      let total = 0
      const series = range(
        2048,
        (i) =>
          (total += exp(-r * t) * max(0, s * exp((r - (v * v) / 2) * t + v * sqrt(t) * z()) - k)) /
          (i + 1),
      )
      return [{ Estimate: series.at(-1), Exact: exact, Error: series.at(-1) - exact }, series]
    },
  ),
  model(
    'Brownian motion',
    ['Drift / year', 'Volatility', 'Years', 'Seed'],
    [0, 1, 1, 42],
    'Start at zero and add μ Δt + σ √Δt Z at each step. The expected terminal value is μT. Holding the seed fixed isolates the effect of each parameter.',
    'Simulated path · 250 steps',
    (m, v, t, seed) => {
      check(t > 0 && v >= 0, 'Use positive time and nonnegative volatility.')
      const z = randomNormal(seed)
      let a = 0
      const path = [0, ...range(250, () => (a += (m * t) / 250 + v * sqrt(t / 250) * z()))]
      return [{ Terminal: a, Expectation: m * t, 'Standard deviation': v * sqrt(t) }, path]
    },
  ),
  model(
    'Distributions · normal',
    ['Mean', 'Std deviation', 'Threshold'],
    [0, 1, 1.96],
    'Center the threshold by subtracting the mean and divide by standard deviation. The area to its left is Φ(z). Change the spread and watch the peak change.',
    'Density · mean ± 4 standard deviations',
    (m, v, x) => {
      check(v > 0, 'Standard deviation must be positive.')
      const z = (x - m) / v
      return [
        { z, 'P(X ≤ threshold)': normal(z), Density: pdf(z) / v },
        curve((u) => pdf(8 * u - 4) / v),
      ]
    },
  ),
  model(
    'Regression · slope test',
    ['Slope', 'Intercept', 'Noise σ', 'Seed'],
    [2, 1, 2, 12],
    'Simulate 30 observations at x = 0…29. Fit a least-squares line. Divide the estimated slope by its standard error for a t test of zero slope with 28 degrees of freedom.',
    'Observed response · x = 0…29',
    (m, c, v, seed) => {
      check(v > 0, 'Use positive noise for the t test.')
      const z = randomNormal(seed),
        y = range(30, (i) => c + m * i + v * z()),
        a = mean(y)
      const xx = sum(y.map((_, i) => (i - 14.5) ** 2)),
        b = sum(y.map((u, i) => (i - 14.5) * (u - a))) / xx
      const d = a - 14.5 * b,
        err = sum(y.map((u, i) => (u - d - b * i) ** 2))
      return [
        {
          Slope: b,
          Intercept: d,
          'R²': 1 - err / sum(y.map((u) => (u - a) ** 2)),
          't statistic': b / sqrt(err / 28 / xx),
        },
        y,
      ]
    },
  ),
  model(
    'Portfolio frontier · minimum risk',
    ['Return A %', 'Return B %', 'Risk A %', 'Risk B %', 'Correlation'],
    [6, 10, 10, 20, 0.2],
    'For each long-only allocation combine variances with 2 w (1−w) ρ σ₁ σ₂. Find the lowest risk point and compare its expected return with either asset. Vary correlation to test diversification.',
    'Portfolio risk % · A weight 0–100%',
    (a, b, x, y, rho) => {
      check(
        abs(rho) <= 1 && min(x, y) >= 0,
        'Correlation must be between −1 and 1. Risk cannot be negative.',
      )
      const cov = x * y * rho,
        den = x * x + y * y - 2 * cov,
        w = den === 0 ? 0.5 : min(1, max(0, (y * y - cov) / den))
      const risk = (u) => sqrt(max(0, (x * u) ** 2 + (y * (1 - u)) ** 2 + 2 * cov * u * (1 - u)))
      return [
        {
          'Weight A %': w * 100,
          'Weight B %': 100 * (1 - w),
          'Return %': a * w + b * (1 - w),
          'Risk %': risk(w),
        },
        curve(risk),
      ]
    },
  ),
  model(
    'Yield curve · zero bonds',
    ['1 year %', '5 years %', '10 years %', 'Face value'],
    [3, 4, 5, 100],
    'Interpolate annual spot rates linearly between tenors. Discount the face value by (1 + spot rate) raised to maturity. Try an inverted curve.',
    'Spot rate % · years 1–10',
    (a, b, c, f) => {
      check(min(a, b, c) > -100, 'Use spot rates above −100%.')
      return [
        {
          '1y price': f / (1 + a / 100),
          '5y price': f / (1 + b / 100) ** 5,
          '10y price': f / (1 + c / 100) ** 10,
        },
        range(10, (i) => (i <= 4 ? a + ((b - a) * i) / 4 : b + ((c - b) * (i - 4)) / 5)),
      ]
    },
  ),
  model(
    'Options · long straddle',
    ['Strike', 'Call cost', 'Put cost', 'Final price'],
    [100, 5, 4, 112],
    'Buy a call and a put with the same strike. Profit equals absolute distance from strike less both premiums. Which price produces the largest loss?',
    'Profit · expiry price 0 to twice strike',
    (k, c, p, s) => {
      check(k > 0 && min(c, p, s) >= 0, 'Use a positive strike and nonnegative prices.')
      return [
        {
          Profit: abs(s - k) - c - p,
          'Lower break-even': k - c - p,
          'Upper break-even': k + c + p,
        },
        curve((x) => abs(2 * k * x - k) - c - p),
      ]
    },
  ),
  model(
    'Value at risk · Gaussian',
    ['Exposure', 'Daily mean %', 'Daily risk %', 'Days'],
    [10000, 0.02, 1, 10],
    'Assume independent normal returns. Multiply daily mean by days and daily risk by √days. Multiply the loss quantile by exposure. VaR is a percentile, not a maximum loss.',
    '95% loss estimate · days 1–30',
    (e, m, s, t) => {
      check(e > 0 && s >= 0 && t > 0, 'Use positive exposure and time and nonnegative risk.')
      const loss = (z, d) => (e * (z * s * sqrt(d) - m * d)) / 100
      return [
        { '95% VaR': loss(1.644854, t), '99% VaR': loss(2.326348, t) },
        range(30, (i) => loss(1.644854, i + 1)),
      ]
    },
  ),
  model(
    'DCF · enterprise value',
    ['First cash flow', 'Growth %', 'WACC %', 'Terminal growth %'],
    [100, 5, 9, 2],
    'Project five annual free cash flows and discount each one. At year five add a growing perpetuity using next year’s cash flow divided by WACC minus terminal growth.',
    'Present value · each forecast year',
    (f, g, r, t) => {
      check(
        r > t && min(g, t) > -100,
        'WACC must exceed terminal growth and growth rates must exceed −100%.',
      )
      const flows = range(5, (i) => (f * (1 + g / 100) ** i) / (1 + r / 100) ** (i + 1)),
        tv = (flows[4] * (100 + t)) / (r - t)
      return [
        { Forecast: sum(flows), 'Discounted terminal': tv, Enterprise: sum(flows) + tv },
        flows,
      ]
    },
  ),
  model(
    'LBO · exit waterfall',
    ['Entry value', 'Initial debt', 'Annual paydown', 'Exit value', 'Years'],
    [500, 300, 30, 650, 5],
    'Equity invested equals entry value less debt. Subtract remaining debt from exit value for proceeds. Annualize the resulting equity multiple. Assume no interim distributions.',
    'Debt balance · entry to exit',
    (a, b, p, e, t) => {
      check(
        a > b && min(b, p, e) >= 0 && t > 0,
        'Use positive entry equity and years with nonnegative debt, paydown and exit value.',
      )
      const debt = max(0, b - p * t),
        multiple = max(0, e - debt) / (a - b)
      return [
        { 'Debt at exit': debt, MOIC: multiple, 'IRR %': 100 * (multiple ** (1 / t) - 1) },
        curve((x) => max(0, b - p * t * x)),
      ]
    },
  ),
  model(
    'M&A · accretion',
    ['Buyer earnings', 'Buyer shares', 'Target earnings', 'New shares', 'Net synergies'],
    [100, 50, 22, 12, 5],
    'Add net earnings and after-tax synergies. Divide by total shares. Compare the combined EPS with buyer EPS. Assume a stock-only deal.',
    'Combined EPS · 0 to twice new shares',
    (a, b, c, d, e) => {
      check(
        min(a, b) > 0 && d >= 0,
        'Use positive buyer earnings and shares, and nonnegative new shares.',
      )
      const eps = (a + c + e) / (b + d)
      return [
        { 'Buyer EPS': a / b, 'New EPS': eps, 'Accretion %': 100 * ((eps * b) / a - 1) },
        curve((x) => (a + c + e) / (b + 2 * d * x)),
      ]
    },
  ),
  model(
    'Statements · earnings to cash',
    ['Revenue', 'Cash costs', 'Depreciation', 'Tax %', 'Δ working capital', 'Capex'],
    [800, 500, 60, 25, 15, 80],
    'Subtract cash costs and depreciation from sales for EBIT. Tax positive operating profit, add back depreciation, then subtract working capital growth and capex.',
    'Cash flow · revenue 50–150%',
    (r, c, d, t, w, k) => {
      check(t >= 0 && t <= 100, 'Tax must be in the range 0–100%.')
      const profit = (x) => x - c - d - (max(0, x - c - d) * t) / 100,
        fcf = (x) => profit(x) + d - w - k
      return [{ EBIT: r - c - d, NOPAT: profit(r), FCF: fcf(r) }, curve((x) => fcf(r * (x + 0.5)))]
    },
  ),
  model(
    'Pairs trading · backtest',
    ['Entry spread', 'Reversion', 'Fee / trade', 'Seed'],
    [1, 0.3, 0.02, 123],
    'Simulate a mean-reverting spread. Buy below the negative threshold and sell above the positive threshold. Close at a zero crossing or at the end. Only the prior position earns the next change.',
    'Cumulative net profit · 250 simulated days',
    (h, r, f, seed) => {
      check(
        h > 0 && r >= 0 && r <= 1 && f >= 0,
        'Use a positive threshold, reversion 0–1 and nonnegative fees.',
      )
      const z = randomNormal(seed)
      let s = 0,
        pos = 0,
        pnl = 0,
        trades = 0
      const data = range(250, (i) => {
        const change = z() - s * r
        pnl += pos * change
        s += change
        const next = i === 249 ? 0 : pos ? (pos * s >= 0 ? 0 : pos) : abs(s) > h ? -Math.sign(s) : 0
        if (next !== pos) {
          pnl -= f
          trades++
          pos = next
        }
        return pnl
      })
      return [{ Trades: trades, Fees: trades * f, 'Net profit': pnl }, data]
    },
  ),
]

const css = [
  ':host{display:block;color-scheme:dark;color:#eef6fc;font:15px/1.55 system-ui,sans-serif;--mint:#8de6cf}',
  '*{box-sizing:border-box}h2{font-size:22px;margin:8px 0 4px;line-height:1.3}p{margin:8px 0 16px;color:#b6c9db}',
  'select,button,textarea,input{font:inherit;color:inherit;border-radius:10px;background:#102030;padding:10px;border:1px solid #344556;width:100%;min-width:0}',
  'button{cursor:pointer;width:auto;background:#223649}button:hover{border-color:var(--mint)}.main{background:var(--mint);color:#102030;font-weight:bold}',
  '.row{display:flex;align-items:center;flex-wrap:wrap;gap:10px;margin:12px 0}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(140px,100%),1fr));gap:12px}',
  'section{padding:clamp(12px,3vw,24px);border:1px solid #304153;background:linear-gradient(145deg,#16293c,#132031);border-radius:20px;margin:16px 0}',
  'label,small{color:#bad0e1;font-size:14px}input{margin-top:5px;color:white}strong{display:block;color:var(--mint);font-size:20px;overflow-wrap:anywhere}',
  'textarea,pre{font:15px/1.6 ui-monospace,monospace;white-space:pre-wrap;overflow-wrap:anywhere}textarea{min-height:200px;resize:vertical}',
  '.error{color:#ffbaaa;margin:10px 0;overflow-wrap:anywhere}svg{display:block;width:100%;height:155px;margin-top:18px}',
  '.table{display:grid;gap:6px;grid-template-columns:20px repeat(4, minmax(100px,1fr));overflow:auto;align-items:center}.table label{text-align:center}',
  '.table input{margin:0;padding:7px}.table small{font-size:12px;color:var(--mint);min-height:19px;display:block;overflow-wrap:anywhere}',
].join('\n')
function stepsForModel(index, values, stats) {
  const [a, b, c, d, e] = values
  const result = Object.keys(stats)[0]
  const final = result + ' = ' + fmt(stats[result])
  switch (index) {
    case 0: {
      const vol = e / 100,
        rate = d / 100
      const x = (log(a / b) + (rate + (vol * vol) / 2) * c) / (vol * sqrt(c)),
        y = x - vol * sqrt(c)
      return [
        'S = spot, K = strike, T = years, r = rate, σ = volatility.',
        'd₁ = (ln(S/K) + (r + σ²/2)T) / (σ√T) = ' + fmt(x),
        'd₂ = d₁ − σ√T = ' + fmt(y),
        'Φ(d₁) = ' + fmt(normal(x)) + ' · Φ(d₂) = ' + fmt(normal(y)),
        'C = ' + fmt(a * normal(x)) + ' − ' + fmt(b * exp(-rate * c) * normal(y)),
        final,
      ]
    }
    case 3:
      return [
        'x − μ = ' + fmt(c - a),
        'z = (x − μ) / σ = ' + fmt((c - a) / b),
        'Φ(z) = ' + fmt(normal((c - a) / b)),
      ]
    case 5:
      return [
        'Covariance = ρ × σA × σB = ' + fmt(c * d * e),
        'Unconstrained w = (σB² − covariance) / (σA² + σB² − 2 covariance).',
        'Restrict weight to [0, 1]. Equal risks with perfect correlation allow any weight.',
        final,
      ]
    case 9:
      return [
        ...range(
          5,
          (i) =>
            'Year ' +
            (i + 1) +
            ' · ' +
            fmt(a * (1 + b / 100) ** i) +
            ' ÷ ' +
            fmt((1 + c / 100) ** (i + 1)) +
            ' = ' +
            fmt((a * (1 + b / 100) ** i) / (1 + c / 100) ** (i + 1)),
        ),
        'Sum = ' + fmt(stats.Forecast),
        'Add discounted terminal value ' +
          fmt(stats['Discounted terminal']) +
          ' for enterprise value ' +
          fmt(stats.Enterprise) +
          '.',
      ]
    case 10:
      return [
        'Entry equity = ' + fmt(a - b),
        'Debt at exit = max(0, ' + b + ' − ' + c + ' × ' + e + ') = ' + fmt(stats['Debt at exit']),
        'Proceeds / entry equity = ' + fmt(stats.MOIC),
        'Annualized return = MOIC^(1 / years) − 1 = ' + fmt(stats['IRR %']) + '%',
      ]
    case 11:
      return [
        'Original EPS = ' + a + ' ÷ ' + b,
        'Combined EPS = ' + fmt(a + c + e) + ' ÷ ' + fmt(b + d),
        'Percentage change = ' + fmt(stats['Accretion %']) + '%',
      ]
    default:
      return []
  }
}
function node(parent, tag, text, cl) {
  const e = document.createElement(tag)
  if (text !== undefined) e.textContent = text
  if (cl) e.className = cl
  parent.append(e)
  return e
}
function button(parent, label, fn, cl) {
  const b = node(parent, 'button', label, cl)
  b.type = 'button'
  b.onclick = fn
  return b
}
function chart(parent, data, title) {
  if (data.length < 2) return
  const lo = min(...data),
    hi = max(...data)
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
  svg.setAttribute('viewBox', '0 0 600 150')
  svg.setAttribute('preserveAspectRatio', 'none')
  svg.setAttribute('role', 'img')
  const desc = title + ' · ' + fmt(lo) + ' to ' + fmt(hi)
  svg.setAttribute('aria-label', desc)
  function line(points, color, width) {
    const path = document.createElementNS(svg.namespaceURI, 'polyline')
    for (const [k, v] of Object.entries({
      points,
      stroke: color,
      'stroke-width': width,
      fill: 'none',
      'vector-effect': 'non-scaling-stroke',
    }))
      path.setAttribute(k, v)
    svg.append(path)
  }
  for (const y of [5, 40, 75, 110, 145]) line('0,' + y + ' 600,' + y, '#34495d', 1)
  line(
    data
      .map(
        (v, i) =>
          (i * 600) / (data.length - 1) +
          ',' +
          (hi === lo ? 75 : 145 - (140 * (v - lo)) / (hi - lo)),
      )
      .join(' '),
    '#8de6cf',
    2.5,
  )
  parent.append(svg)
  const caption = node(parent, 'small', desc)
  svg.onpointermove = (e) => {
    const rect = svg.getBoundingClientRect()
    const i = Math.round((data.length - 1) * max(0, min(1, (e.clientX - rect.left) / rect.width)))
    caption.textContent =
      title + ' · sample ' + (i + 1) + ' of ' + data.length + ' · ' + fmt(data[i])
  }
  svg.onpointerleave = () => (caption.textContent = desc)
}
const samples = {
  python:
    'import numpy as np\nimport pandas as pd\nimport matplotlib.pyplot as plt\nfrom scipy import stats\nx = np.linspace(-3,3,101)\ny = stats.norm.pdf(x)\nplt.plot(y)\navg = np.mean(pd.Series([3,5,7]))\nassert avg == 5',
  scratchpad:
    'principal = 1000\nrate = 0.05\nyears = 5\nfuture = principal * (1 + rate)^years\nfuture / (1 + rate)^years',
}
const templates = [
  [
    'Project NPV',
    {
      a1: '0.1',
      b1: '-1000',
      b2: '450',
      b3: '450',
      b4: '450',
      c1: '=B1+NPV(A1,B2:B4)',
      c2: '=IRR(B1:B4)',
    },
    'A1 is the discount rate. B1 is the investment, followed by three inflows. C1 and C2 give NPV and IRR.',
  ],
  [
    'Monthly loan',
    { a1: '0.06', b1: '36', c1: '10000', d1: '=-PMT(A1/12,B1,C1)' },
    'A1 is the annual rate. B1 counts months. C1 is principal. D1 is the monthly payment.',
  ],
  ['Blank', {}, 'Enter a number or a formula such as =SUM(A1:A3). Use decimals for rates.'],
]
export function mountLab(host, options, send) {
  const root = host.shadowRoot || host.attachShadow({ mode: 'open' })
  root.replaceChildren()
  node(root, 'style', css)
  const raw = options.text.slice(0, 65536).trim()
  const slug = (s) => s.toLowerCase().replace(/[^a-z0-9]/g, '')
  const labels = ['Scratchpad', 'Numerical notebook', 'Spreadsheet', ...models.map((m) => m.title)]
  const pick = node(root, 'select')
  pick.setAttribute('aria-label', 'Experiment')
  labels.forEach((s, i) => (node(pick, 'option', s).value = String(i)))
  const area = node(root, 'div')
  const message = node(root, 'p', undefined, 'error')
  message.setAttribute('role', 'status')
  const manage = node(root, 'div', undefined, 'row')
  let snapshot
  const report = (s) => (message.textContent = s)
  function run(fn) {
    try {
      report('')
      fn()
    } catch (e) {
      report(e.message)
    }
  }
  function show(index, initial = {}) {
    area.replaceChildren()
    pick.selectedIndex = index
    snapshot = undefined
    const section = node(area, 'section')
    const state = { index }
    snapshot = () => JSON.stringify(state)
    if (index >= 3) {
      const m = models[index - 3]
      node(section, 'h2', m.title)
      node(section, 'p', m.lesson)
      const controls = node(section, 'div', undefined, 'grid')
      const result = node(section, 'div')
      const challenge = node(area, 'div', undefined, 'row')
      const question = node(challenge, 'label')
      const prediction = node(question, 'input')
      prediction.placeholder = 'Enter your estimate'
      const msg = node(area, 'p')
      let target,
        metric,
        hint = 0
      function calculate() {
        result.replaceChildren()
        msg.textContent = ''
        target = undefined
        prediction.value = ''
        hint = 0
        run(() => {
          const [stats, data] = m.compute(
            ...state.values.map((x) => {
              check(String(x).trim(), 'Complete all fields.')
              return finite(Number(x))
            }),
          )
          Object.values(stats).forEach(finite)
          data.forEach(finite)
          metric = Object.keys(stats)[0]
          target = stats[metric]
          question.firstChild.textContent = 'Predict ' + metric.toLowerCase() + ' within 1%'
          chart(result, data, m.axis)
          const details = node(result, 'details')
          node(details, 'summary', 'Show calculated values')
          const steps = stepsForModel(index - 3, state.values.map(Number), stats)
          const grid = node(details, 'div', undefined, 'grid')
          for (const [label, n] of Object.entries(stats))
            node(node(grid, 'div', label), 'strong', fmt(n))
          if (steps.length) {
            const list = node(details, 'ol')
            steps.forEach((line) => node(list, 'li', line))
          }
        })
      }
      question.prepend(document.createTextNode('Prediction'))
      state.values = m.labels.map((key, i) => {
        const input = node(node(controls, 'label', key), 'input')
        input.type = 'number'
        input.step = 'any'
        input.value = String(initial.values?.[i] ?? m.defaults[i])
        input.oninput = () => {
          state.values[i] = input.value
          calculate()
        }
        return input.value
      })
      button(
        challenge,
        'Check',
        () => {
          msg.textContent =
            target === undefined
              ? 'Check inputs.'
              : !prediction.value.trim()
                ? 'Enter an estimate first.'
                : abs(+prediction.value - target) <= max(0.0001, 0.01 * abs(target))
                  ? 'Correct. Change one input and try again.'
                  : 'Try again. Use the hints to narrow it down.'
        },
        'main',
      )
      button(challenge, 'Hint', () => {
        if (target !== undefined)
          msg.textContent =
            hint++ === 0
              ? m.lesson.split('. ')[0] + '.'
              : hint === 2
                ? 'Between ' +
                  fmt(target - abs(target) * 0.2) +
                  ' and ' +
                  fmt(target + abs(target) * 0.2)
                : metric + ' = ' + fmt(target)
      })
      button(challenge, 'Reset', () => show(index))
      calculate()
    } else if (index === 2) {
      const menu = node(section, 'div', undefined, 'row')
      const drill = {
        cells: { a1: '.1', b1: '-1000', b2: '450', b3: '450', b4: '450' },
        help: 'Project valuation · Calculate the net present value in C1 and internal rate of return in C2. A1 is the annual discount rate. B1 is the purchase price. B2 to B4 are subsequent annual cash flows.',
        checks: { C1: 119.0833959429, C2: irr([-1000, 450, 450, 450]) },
        hints: [
          'NPV discounts future cash flows. Add the initial cost separately.',
          'Use a range like B2:B4 to refer to future inflows.',
          'Try =B1+NPV(A1,B2:B4) and =IRR(B1:B4).',
        ],
      }
      button(menu, 'Try an exercise', () => show(2, drill))
      templates.forEach(([label, cells, help]) =>
        button(menu, label, () => show(2, { cells, help })),
      )
      const inputCells = Object.entries(initial.cells ?? templates[0][1])
      check(inputCells.length <= 792, 'Use at most eight columns and 99 rows.')
      const cells = {}
      let rows = 8,
        cols = 4
      for (const [raw, v] of inputCells) {
        const key = raw.toLowerCase()
        check(/^[a-h][1-9]\d?$/.test(key), 'Use references from A1 to H99.')
        check(String(v).length <= 1024, 'Split this formula into smaller steps.')
        cells[key] = String(v)
        rows = max(rows, Number(key.slice(1)))
        cols = max(cols, key.charCodeAt(0) - 96)
      }
      state.help = String(
        initial.help ??
          (initial.cells ? 'Use numbers and formulas such as =SUM(A1:A3).' : templates[0][2]),
      ).slice(0, 2048)
      node(section, 'p', state.help)
      const table = node(section, 'div', undefined, 'table')
      table.style.gridTemplateColumns = '24px repeat(' + cols + ',minmax(112px,1fr))'
      table.style.maxHeight = '470px'
      table.style.paddingBottom = '12px'
      const outputs = {}
      state.cells = {}
      const tools = node(section, 'div', undefined, 'row')
      const answer = node(section, 'p')
      const graph = node(section, 'div')
      const select = node(tools, 'select')
      select.setAttribute('aria-label', 'Plot worksheet column')
      node(select, 'option', 'Plot a column…').value = ''
      const columns = 'abcdefgh'.slice(0, cols)
      for (const key of columns)
        node(select, 'option', 'Plot column ' + key.toUpperCase()).value = key
      select.value = columns.includes(initial.plot) ? initial.plot : ''
      function calculate() {
        answer.textContent = ''
        graph.replaceChildren()
        Object.values(outputs).forEach((el) => (el.textContent = ''))
        state.plot = select.value
        run(() => {
          const values = sheet(state.cells)
          values.forEach((v, key) => (outputs[key].textContent = fmt(v)))
          if (state.plot) {
            const data = range(rows, (i) => values.get(state.plot + (i + 1))).filter(
              Number.isFinite,
            )
            if (data.length >= 2)
              chart(graph, data, 'Column ' + state.plot.toUpperCase() + ' · filled cells')
            else node(graph, 'p', 'Enter two values in this column to plot a line.')
          }
        })
      }
      select.onchange = calculate
      for (const key of [' ', ...columns.toUpperCase()]) node(table, 'label', key)
      for (let i = 1; i <= rows; i++) {
        node(table, 'label', i)
        for (const c of columns) {
          const key = c + i,
            cell = node(table, 'div'),
            input = node(cell, 'input')
          input.setAttribute('aria-label', key.toUpperCase())
          input.maxLength = 1024
          input.value = cells[key] ?? ''
          state.cells[key] = input.value
          outputs[key] = node(cell, 'small')
          input.oninput = () => {
            state.cells[key] = input.value
            calculate()
          }
        }
      }
      calculate()
      if (initial.checks && Object.keys(initial.checks).length > 0) {
        check(Object.keys(initial.checks).length <= 792, 'Too many exercise checks.')
        state.checks = initial.checks
        state.hints = Array.isArray(initial.hints)
          ? initial.hints.slice(0, 8).map((s) => String(s).slice(0, 512))
          : []
        state.tolerance = Number.isFinite(initial.tolerance) ? abs(initial.tolerance) : 0.0001
        button(
          tools,
          'Check answers',
          () =>
            run(() => {
              const checks = verifyCells(state.cells, state.checks, state.tolerance)
              const misses = checks.filter((x) => !x.correct)
              answer.textContent = misses.length
                ? 'Review ' +
                  misses.map((x) => x.ref).join(', ') +
                  ' · ' +
                  (checks.length - misses.length) +
                  ' of ' +
                  checks.length +
                  ' correct.'
                : '✓ All answers correct.'
            }),
          'main',
        )
        let idx = 0
        if (state.hints.length)
          button(tools, 'Next hint', () => {
            answer.textContent = state.hints[idx++ % state.hints.length]
          })
      }
      if (rows < 99)
        button(tools, 'Add rows', () =>
          run(() =>
            show(2, { ...state, cells: { ...state.cells, ['a' + min(99, rows + 4)]: '' } }),
          ),
        )
      if (cols < 8)
        button(tools, 'Add column', () =>
          run(() => show(2, { ...state, cells: { ...state.cells, ['abcdefgh'[cols] + '1']: '' } })),
        )
      button(tools, 'Export to Excel', () => run(() => send('excel', excel(state.cells))))
    } else {
      const kind = index ? 'python' : 'scratchpad'
      node(section, 'h2', labels[index])
      node(
        section,
        'p',
        index
          ? 'A safe Python-style numerical subset. Supports arrays, pd.Series, np.mean, np.std, np.linspace, stats.norm.cdf, plt.plot(y) and assert x == y. Run with Ctrl + Enter. Imported code is untrusted. Review it before using another Python runtime.'
          : 'Define a variable on each line and build your solution step by step. Try sqrt, log, sin, exp, npv, ^ and plot([1,2,3]).',
      )
      const input = node(section, 'textarea')
      input.setAttribute('aria-label', 'Calculation steps')
      input.spellcheck = false
      input.maxLength = 65536
      state.source = input.value = String(initial.source ?? samples[kind]).slice(0, 65536)
      const tools = node(section, 'div', undefined, 'row'),
        out = node(section, 'div')
      input.oninput = () => {
        state.source = input.value
        out.replaceChildren()
      }
      input.onkeydown = (e) => {
        if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
          e.preventDefault()
          tools.firstChild.click()
        }
      }
      button(
        tools,
        'Run',
        () =>
          run(() => {
            out.replaceChildren()
            const { steps, plot } = notebook(input.value)
            node(out, 'pre', steps.join('\n'))
            chart(out, plot, 'Series')
          }),
        'main',
      )
      button(tools, 'Load example', () => show(index))
      if (index === 1)
        button(tools, 'Export notebook', () =>
          send(
            'notebook',
            JSON.stringify({
              nbformat: 4,
              nbformat_minor: 4,
              metadata: {
                kernelspec: { display_name: 'Python 3', language: 'python', name: 'python3' },
              },
              cells: [
                {
                  cell_type: 'code',
                  metadata: {},
                  source: input.value,
                  outputs: [],
                  execution_count: null,
                },
              ],
            }),
          ),
        )
    }
  }
  function accept(text) {
    run(() => {
      const file = JSON.parse(text)
      if (Array.isArray(file.cells)) {
        const source = readNotebook(text)
        check(source.length <= 65536, 'Split the notebook into smaller sections.')
        show(1, { source })
      } else {
        check(
          Number.isInteger(file.index) && file.index >= 0 && file.index < labels.length,
          'Choose a saved Academy experiment or .ipynb.',
        )
        show(file.index, file)
      }
    })
  }
  button(manage, 'Save experiment', () =>
    run(() => {
      check(snapshot, 'Choose an experiment first.')
      send('save', snapshot())
    }),
  )
  button(manage, 'Open experiment or .ipynb', () => send('open', ''))
  node(root, 'small', 'Practice with simulated data. Saved files stay on your device.')
  pick.onchange = () => run(() => show(pick.selectedIndex))
  run(() => {
    if (options.kind === 'python')
      return show(1, { source: raw.startsWith('{') ? readNotebook(raw) : raw })
    if (options.kind === 'spreadsheet') {
      const sheet = raw.startsWith('{')
        ? JSON.parse(raw)
        : Object.fromEntries(
            raw
              .split('\n')
              .flatMap((row, i) => row.split('\t').map((v, j) => ['abcdefgh'[j] + (i + 1), v])),
          )
      return show(2, sheet.cells ? sheet : { cells: sheet })
    }
    if (options.kind === 'scratchpad') return show(0, { source: raw })
    const config = options.kind === 'lab' && raw.startsWith('{') ? JSON.parse(raw) : {}
    const normalized = slug(String(config.model ?? raw))
    const alias = {
      var: 8,
      options: 7,
      greeks: 0,
      montecarlo: 1,
      frontier: 5,
      ma: 11,
      backtest: 13,
    }
    const ix = Object.hasOwn(alias, normalized)
      ? alias[normalized]
      : [
          'blackscholes',
          'montecarlo',
          'brownian',
          'distribution',
          'regression',
          'portfolio',
          'yieldcurve',
          'straddle',
          'valueatrisk',
          'dcf',
          'lbo',
          'accretion',
          'statements',
          'pairs',
        ].findIndex((s) => normalized.includes(s))
    if (ix >= 0) show(3 + ix, config)
    else if (options.kind === 'lab') {
      show(3)
      report('Choose a lab from the menu above.')
    } else show(0, raw.length && raw.length <= 512 && /[0-9=+*/^]/.test(raw) ? { source: raw } : {})
  })
  if (!snapshot) {
    const error = message.textContent
    show(0)
    report(error)
  }
  return { accept, report }
}
