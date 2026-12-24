#!/usr/bin/env node
/**
 * Static API contract gate: verifies every reachable frontend `api.<method>(...)` call
 * against Go `http.ServeMux` route registrations (method + exact path pattern).
 *
 * Usage: node scripts/check-api-contract.mjs (run from `web/` or repo root)
 */
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import ts from 'typescript'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const WEB_DIR = path.resolve(__dirname, '..')
const REPO_ROOT = path.resolve(WEB_DIR, '..')
const WEB_SRC = path.join(WEB_DIR, 'src')

const HTTP_METHODS = new Set(['GET', 'POST', 'PUT', 'DELETE', 'PATCH', 'HEAD', 'OPTIONS'])

/**
 * Dynamic calls whose runtime URL comes from caller props/server-returned paths (not a static literal).
 * Keep this list minimal and audited — every entry must correspond to a server-controlled path or
 * multi-endpoint helper whose callers pass verified routes.
 */
const ALLOWED_DYNAMIC_CALLS = new Set([
  'src/App.vue:GET', // dynamic system/setting/public/* or global bootstrap helper
  'src/api/configuration.ts:GET', // shared cache wrapper getSharedConfiguration(path)
  'src/api/manage.ts:POST', // manageTarget(endpoint) -> callers checked explicitly
  'src/components/dialog/AddDownloadDialog.vue:POST', // props.media ? 'download/' : 'download/add'
  'src/components/dialog/ReorganizeDialog.vue:POST', // manual/reorganize dynamic endpoint
  'src/components/dialog/SearchBarDialog.vue:GET', // media/search vs recommend
  'src/components/dialog/SubscribeEditDialog.vue:GET', // subscribe config key
  'src/components/dialog/SubscribeEditDialog.vue:POST', // subscribe config key
  'src/components/input/PathInput.vue:POST', // storage/list
  'src/composables/useMediaSubscribe.ts:GET', // system/setting/*
  'src/composables/useMediaSubscribe.ts:POST', // subscribe/
  'src/composables/useMediaSubscribe.ts:PUT', // subscribe/
  'src/views/dashboard/MediaRecommend.vue:GET', // server-provided discover/recommend source path
  'src/views/discover/PersonCardListView.vue:GET', // props.apipath (tmdb/douban/bangumi credits)
  'src/views/discover/PersonCardSlideView.vue:GET', // props.apipath
  'src/views/discover/MediaDetailView.vue:GET', // dynamic source detail/recommend/similar path
  'src/views/subscribe/SubscribePopularView.vue:GET', // props.apipath
  'src/views/system/WordsView.vue:GET', // textSectionSettings[section].endpoint -> system/setting/{key}
  'src/views/system/WordsView.vue:POST', // setting.endpoint -> system/setting/{key}
  'src/views/toolbox/useToolboxState.ts:POST', // toolbox dynamic action endpoint
])

// Native fetch() calls targeting arbitrary external/image URLs rather than YoMuse backend API routes.
const ALLOWED_DYNAMIC_FETCH_CALLS = new Set([
  'src/@core/utils/corsImage.ts:GET', // external poster/backdrop CORS image proxy check
])

// Explicit virtual route aliases for Go dispatchers that branch on {action} path values.
const EXTRA_GO_ROUTES = [
  { method: 'GET', path: '/api/v1/subscribe/{id}/activity', file: 'internal/subscribe/actions.go:dispatcher' },
]

function walkFiles(dir, predicate, out = []) {
  if (!fs.existsSync(dir)) return out
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === '__tests__') continue
      walkFiles(full, predicate, out)
    } else if (predicate(full)) {
      out.push(full)
    }
  }
  return out
}

// 1. Parse Go ServeMux routes
function collectGoRoutes() {
  const routes = [...EXTRA_GO_ROUTES]
  const subtreeViolations = []
  const goFiles = [
    ...walkFiles(path.join(REPO_ROOT, 'internal'), f => f.endsWith('.go') && !f.endsWith('_test.go')),
    ...walkFiles(path.join(REPO_ROOT, 'cmd'), f => f.endsWith('.go') && !f.endsWith('_test.go')),
  ]
  const rx = /\b(?:mux|r)\.Handle(?:Func)?\s*\(\s*"([^"]+)"/g
  for (const file of goFiles) {
    const content = fs.readFileSync(file, 'utf8')
    const rel = path.relative(REPO_ROOT, file).replace(/\\/g, '/')
    for (const m of content.matchAll(rx)) {
      const raw = m[1]
      if (raw === '/' || raw === 'GET /healthz') continue
      const line = content.slice(0, m.index).split('\n').length
      const spaceIdx = raw.indexOf(' ')
      let method = 'ANY'
      let routePath = raw
      if (spaceIdx > 0 && HTTP_METHODS.has(raw.slice(0, spaceIdx))) {
        method = raw.slice(0, spaceIdx)
        routePath = raw.slice(spaceIdx + 1)
      }
      if (routePath.startsWith('/api/v1/') && routePath.endsWith('/')) {
        subtreeViolations.push(`${rel}:${line} registers trailing-slash subtree "${raw}" (use "{$}" to prevent swallowing unmatched subpaths)`)
      }
      routes.push({ method, path: routePath, file: `${rel}:${line}` })
    }
  }
  return { routes, subtreeViolations }
}

function splitSegments(p) {
  let clean = p.endsWith('{$}') ? p.slice(0, -3) : p
  while (clean.endsWith('/')) clean = clean.slice(0, -1)
  return clean.split('/').filter(Boolean)
}

function isGoWildcard(seg) {
  return /^\{[^}]+\}$/.test(seg)
}

function matchGoRoute(method, normUrl, goRoutes) {
  const callSegs = splitSegments(normUrl)
  const exactMatches = []
  const methodMismatches = []

  for (const r of goRoutes) {
    const rSegs = splitSegments(r.path)
    // Skip generic {id}/{action} dispatcher directly; its concrete action is in EXTRA_GO_ROUTES.
    if (r.path === '/api/v1/subscribe/{id}/{action}') continue
    let matched = false
    if (rSegs.length > 0 && rSegs[rSegs.length - 1].endsWith('...}')) {
      const prefix = rSegs.slice(0, -1)
      if (callSegs.length >= prefix.length) {
        matched = prefix.every((s, i) => isGoWildcard(s) || s === callSegs[i])
      }
    } else if (rSegs.length === callSegs.length) {
      matched = rSegs.every((s, i) => {
        if (isGoWildcard(s)) {
          // Guard against numeric/param wildcards swallowing literal sub-resource words like tmdb/{id}/{season} vs tmdb/person/{id}
          if (r.path === '/api/v1/tmdb/{id}/{season}' && i === 3 && callSegs[i] !== '{param}' && !/^\d+$/.test(callSegs[i])) {
            return false
          }
          return true
        }
        return s === callSegs[i] || callSegs[i] === '{param}'
      })
    }
    if (!matched) continue
    if (r.method === 'ANY' || r.method === method) {
      exactMatches.push(r)
    } else {
      methodMismatches.push(r)
    }
  }
  return { exactMatches, methodMismatches }
}

// 2. Compute reachable web/src files from main.ts
function collectReachableWebFiles() {
  const autoCompMap = new Map()
  const compDts = path.join(WEB_DIR, 'components.d.ts')
  if (fs.existsSync(compDts)) {
    const txt = fs.readFileSync(compDts, 'utf8')
    for (const line of txt.split('\n')) {
      const colonIdx = line.indexOf(": typeof import('")
      if (colonIdx <= 0) continue
      const cname = line.slice(0, colonIdx).trim()
      const start = colonIdx + ": typeof import('".length
      const end = line.indexOf("')['default']", start)
      if (!cname || end <= start) continue
      const resolved = path.resolve(WEB_DIR, line.slice(start, end))
      if (fs.existsSync(resolved)) autoCompMap.set(cname, resolved)
    }
  }

  function resolveImport(srcFile, spec) {
    let base
    if (spec.startsWith('@/')) base = path.join(WEB_SRC, spec.slice(2))
    else if (spec.startsWith('@core/')) base = path.join(WEB_SRC, '@core', spec.slice(6))
    else if (spec.startsWith('@layouts/')) base = path.join(WEB_SRC, '@layouts', spec.slice(9))
    else if (spec.startsWith('.')) base = path.resolve(path.dirname(srcFile), spec)
    else return null

    const candidates = [
      base,
      `${base}.ts`,
      `${base}.vue`,
      `${base}.js`,
      path.join(base, 'index.ts'),
      path.join(base, 'index.vue'),
      path.join(base, 'index.js'),
    ]
    for (const c of candidates) {
      if (fs.existsSync(c) && fs.statSync(c).isFile()) return path.normalize(c)
    }
    return null
  }

  const entry = path.normalize(path.join(WEB_SRC, 'main.ts'))
  const visited = new Set()
  const queue = [entry]
  const importRx = /(?:from\s+|import\s*\(\s*|import\s+)['"]([^'"]+)['"]/g

  while (queue.length > 0) {
    const cur = queue.shift()
    if (visited.has(cur) || !fs.existsSync(cur)) continue
    visited.add(cur)
    const txt = fs.readFileSync(cur, 'utf8')
    for (const m of txt.matchAll(importRx)) {
      const tgt = resolveImport(cur, m[1])
      if (tgt && !visited.has(tgt)) queue.push(tgt)
    }
    if (cur.endsWith('.vue')) {
      for (const [cname, cpath] of autoCompMap.entries()) {
        if (visited.has(cpath)) continue
        const kebab = cname.replace(/(?<!^)(?=[A-Z])/g, '-').toLowerCase()
        if (txt.includes(`<${cname}`) || txt.includes(`<${kebab}`)) {
          queue.push(cpath)
        }
      }
    }
  }
  return [...visited].sort()
}

// 3. Extract script blocks from .vue or read .ts
function extractScripts(filePath) {
  const raw = fs.readFileSync(filePath, 'utf8')
  if (!filePath.endsWith('.vue')) {
    return [{ code: raw, lineOffset: 0 }]
  }
  const blocks = []
  const rx = /<script\b[^>]*>([\s\S]*?)<\/script>/gi
  for (const m of raw.matchAll(rx)) {
    const startIdx = m.index + m[0].indexOf('>') + 1
    const lineOffset = raw.slice(0, startIdx).split('\n').length - 1
    blocks.push({ code: m[1], lineOffset })
  }
  return blocks
}

function collectStringConsts(sf) {
  const consts = new Map()
  function visit(node) {
    if (
      ts.isVariableDeclaration(node) &&
      ts.isIdentifier(node.name) &&
      node.initializer &&
      node.parent &&
      ts.isVariableDeclarationList(node.parent) &&
      Boolean(node.parent.flags & ts.NodeFlags.Const)
    ) {
      const val = evalStringExpr(node.initializer, consts)
      if (val && val.length === 1 && !val[0].includes('{param}')) {
        consts.set(node.name.text, val[0])
      }
    }
    ts.forEachChild(node, visit)
  }
  visit(sf)
  return consts
}

function evalStringExpr(node, consts) {
  if (!node) return null
  if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
    return [node.text]
  }
  if (ts.isParenthesizedExpression(node)) {
    return evalStringExpr(node.expression, consts)
  }
  if (ts.isIdentifier(node)) {
    if (consts.has(node.text)) return [consts.get(node.text)]
    return null
  }
  if (ts.isConditionalExpression(node)) {
    const a = evalStringExpr(node.whenTrue, consts)
    const b = evalStringExpr(node.whenFalse, consts)
    if (a && b) return [...a, ...b]
    return null
  }
  if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    const left = evalStringExpr(node.left, consts)
    const right = evalStringExpr(node.right, consts) ?? ['{param}']
    if (!left) return null
    const out = []
    for (const l of left) {
      for (const r of right) out.push(l + r)
    }
    return out
  }
  if (ts.isTemplateExpression(node)) {
    let partials = [node.head.text]
    for (const span of node.templateSpans) {
      const vals = evalStringExpr(span.expression, consts) ?? ['{param}']
      const next = []
      for (const p of partials) {
        for (const v of vals) next.push(p + v + span.literal.text)
      }
      partials = next
    }
    // Reject if the entire template started with an unresolved dynamic prefix like `${unknown}/foo`
    if (partials.every(p => p.startsWith('{param}'))) return null
    return partials
  }
  return null
}

function normalizeUrl(raw) {
  const noQuery = raw.split('?')[0].trim()
  if (noQuery.startsWith('/api/v1/')) return noQuery
  if (noQuery.startsWith('api/v1/')) return '/' + noQuery
  if (noQuery.startsWith('/')) {
    if (noQuery.startsWith('/api/') || noQuery.startsWith('/play/')) return noQuery
    return '/api/v1' + noQuery
  }
  return '/api/v1/' + noQuery
}

function evalFetchUrlExpr(node, consts) {
  if (!node) return null
  if (ts.isNewExpression(node) && ts.isIdentifier(node.expression) && node.expression.text === 'URL' && node.arguments?.length > 0) {
    return evalStringExpr(node.arguments[0], consts)
  }
  const direct = evalStringExpr(node, consts)
  if (direct) return direct
  // Handle `baseUrl + '/login/initialization'` where baseUrl comes from import.meta.env.VITE_API_BASE_URL.
  if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.PlusToken) {
    const right = evalStringExpr(node.right, consts)
    if (right && right.length > 0 && right.every(r => r.startsWith('/'))) {
      return right
    }
  }
  return null
}

function extractFetchMethod(initArg) {
  if (!initArg || !ts.isObjectLiteralExpression(initArg)) return 'GET'
  for (const prop of initArg.properties) {
    if (ts.isPropertyAssignment(prop)) {
      const propName = ts.isIdentifier(prop.name)
        ? prop.name.text
        : ts.isStringLiteral(prop.name)
          ? prop.name.text
          : null
      if (propName === 'method') {
        if (ts.isStringLiteral(prop.initializer) || ts.isNoSubstitutionTemplateLiteral(prop.initializer)) {
          return prop.initializer.text.toUpperCase()
        }
      }
    }
  }
  return 'GET'
}

function scanFrontendCalls(files) {
  const calls = []
  const dynamicUnresolved = []
  const apiMethods = new Set(['get', 'post', 'put', 'delete', 'patch'])

  for (const file of files) {
    const rel = path.relative(WEB_DIR, file).replace(/\\/g, '/')
    for (const block of extractScripts(file)) {
      const sf = ts.createSourceFile(file, block.code, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS)
      const consts = collectStringConsts(sf)

      // Also track local `const x = baseUrl + '/path'` / `const x = new URL('path', base)` for fetch().
      function collectFetchConsts(node) {
        if (
          ts.isVariableDeclaration(node) &&
          ts.isIdentifier(node.name) &&
          node.initializer &&
          node.parent &&
          ts.isVariableDeclarationList(node.parent) &&
          Boolean(node.parent.flags & ts.NodeFlags.Const) &&
          !consts.has(node.name.text)
        ) {
          const val = evalFetchUrlExpr(node.initializer, consts)
          if (val && val.length === 1 && val[0].trim() !== '' && !val[0].includes('{param}')) {
            consts.set(node.name.text, val[0])
          }
        }
        ts.forEachChild(node, collectFetchConsts)
      }
      collectFetchConsts(sf)

      function visit(node) {
        if (ts.isCallExpression(node) && node.arguments.length > 0) {
          const isApiCall =
            ts.isPropertyAccessExpression(node.expression) &&
            ts.isIdentifier(node.expression.expression) &&
            node.expression.expression.text === 'api' &&
            apiMethods.has(node.expression.name.text)
          const isGlobalFetch =
            (ts.isIdentifier(node.expression) && node.expression.text === 'fetch') ||
            (ts.isPropertyAccessExpression(node.expression) &&
              ts.isIdentifier(node.expression.expression) &&
              (node.expression.expression.text === 'window' || node.expression.expression.text === 'globalThis') &&
              node.expression.name.text === 'fetch')

          if (isApiCall) {
            const method = node.expression.name.text.toUpperCase()
            const pos = sf.getLineAndCharacterOfPosition(node.getStart(sf))
            const line = pos.line + 1 + block.lineOffset
            const urls = evalStringExpr(node.arguments[0], consts)
            if (urls && urls.length > 0) {
              for (const raw of urls) {
                calls.push({ file: `${rel}:${line}`, method, raw, norm: normalizeUrl(raw) })
              }
            } else {
              const key = `${rel}:${method}`
              if (!ALLOWED_DYNAMIC_CALLS.has(key)) {
                dynamicUnresolved.push({ file: `${rel}:${line}`, method, expr: node.arguments[0].getText(sf) })
              }
            }
          } else if (isGlobalFetch) {
            const method = extractFetchMethod(node.arguments[1])
            const pos = sf.getLineAndCharacterOfPosition(node.getStart(sf))
            const line = pos.line + 1 + block.lineOffset
            const urls = evalFetchUrlExpr(node.arguments[0], consts)
            if (urls && urls.length > 0) {
              for (const raw of urls) {
                if (/^https?:\/\//i.test(raw)) continue
                calls.push({ file: `${rel}:${line}`, method, raw, norm: normalizeUrl(raw) })
              }
            } else {
              const key = `${rel}:${method}`
              if (!ALLOWED_DYNAMIC_FETCH_CALLS.has(key)) {
                dynamicUnresolved.push({ file: `${rel}:${line}`, method, expr: `fetch(${node.arguments[0].getText(sf)})` })
              }
            }
          }
        }
        ts.forEachChild(node, visit)
      }
      visit(sf)
    }
  }
  return { calls, dynamicUnresolved }
}

// Run check
const { routes: goRoutes, subtreeViolations } = collectGoRoutes()
const webFiles = collectReachableWebFiles()
const { calls, dynamicUnresolved } = scanFrontendCalls(webFiles)

const missing = []
const mismatched = []
let matchedCount = 0

for (const call of calls) {
  const { exactMatches, methodMismatches } = matchGoRoute(call.method, call.norm, goRoutes)
  if (exactMatches.length > 0) {
    matchedCount++
  } else if (methodMismatches.length > 0) {
    mismatched.push({ ...call, backend: methodMismatches.map(r => `${r.method} ${r.path} (${r.file})`) })
  } else {
    missing.push(call)
  }
}

console.log(`[api-contract] Go routes: ${goRoutes.length} | Reachable web files: ${webFiles.length} | Checked calls: ${calls.length} (matched: ${matchedCount})`)

if (subtreeViolations.length > 0) {
  console.error(`\n[SUBTREE_WILDCARD_ROUTE] (${subtreeViolations.length}):`)
  for (const v of subtreeViolations) console.error(`  - ${v}`)
}
if (mismatched.length > 0) {
  console.error(`\n[METHOD_MISMATCH] (${mismatched.length}):`)
  for (const m of mismatched) console.error(`  - ${m.method.padEnd(6)} ${m.raw} @ web/${m.file}  (backend: ${m.backend.join(', ')})`)
}
if (missing.length > 0) {
  console.error(`\n[UNMATCHED_ROUTE] (${missing.length}):`)
  for (const m of missing) console.error(`  - ${m.method.padEnd(6)} ${m.raw} @ web/${m.file}`)
}
if (dynamicUnresolved.length > 0) {
  console.error(`\n[UNRESOLVED_DYNAMIC_URL] (${dynamicUnresolved.length}):`)
  for (const d of dynamicUnresolved) console.error(`  - ${d.method.padEnd(6)} (${d.expr}) @ web/${d.file}`)
}

const totalErrors = subtreeViolations.length + mismatched.length + missing.length + dynamicUnresolved.length
if (totalErrors > 0) {
  console.error(`\n[api-contract] FAILED with ${totalErrors} violation(s).`)
  process.exit(1)
}
console.log('[api-contract] OK — all reachable frontend API calls match Go backend routes.')
