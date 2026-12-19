// Add a local cost receipt to the actual Metapi 1.4.0 success callbacks.
// No changes to the release directory, pricing logic, credentials or request body.
import { registerHooks } from 'node:module'
import { createHash } from 'node:crypto'
import { createConnection } from 'node:net'

const bundleHash = '25e51dab22b8fc13c78a03b47a05d44cfbf78aaca1c289b5ed588c4774bcf66d'
const path = process.env.METAPI_COST_SOCKET
const keyID = Number(process.env.METAPI_COST_KEY_ID)
const header = 'x-metapi-settle-id'
const pending = new WeakMap()
const receipts = {
  start(req, reply, auth) {
    const id = req.headers[header]
    delete req.headers[header]
    if (!id || auth?.source !== 'managed' || auth.keyId !== keyID ||
        typeof id !== 'string' || !/^[a-f0-9]{32}$/.test(id)) return
    pending.set(req, id)
    // An explicit marker lets the consumer skip waiting when the meter is unavailable.
    if (!reply.raw.headersSent && !/^\/v1(?:beta|alpha)\//.test(req.raw.url)) {
      reply.raw.setHeader('X-Metapi-Cost-Receipt', '1')
    }
  },
  issue(req, amount, channel) {
    const id = pending.get(req)
    if (!id) return
    // Exactly one successful route per HTTP attempt. New API retries have separate IDs.
    pending.delete(req)
    const micros = Math.round(amount * 1000000)
    const route = Number.isSafeInteger(channel) && channel > 0 ? channel : 0
    if (!Number.isSafeInteger(micros) || micros < 0) return
    try {
      const socket = createConnection({path})
      socket.setTimeout(3000, () => socket.destroy())
      socket.on('error', err => console.error('[route-cost] receipt delivery failed', err.code))
      socket.end(id + ' ' + micros + ' ' + route + '\n')
    } catch {
      console.error('[route-cost] receipt transport unavailable')
    }
  }
}
if (path && Number.isInteger(keyID) && keyID > 0) {
  registerHooks({
    load(url, context, nextLoad) {
      const result = nextLoad(url, context)
      if (!url.endsWith('/dist/server/index.js') || !result.source) return result
      if (createHash('sha256').update(result.source).digest('hex') !== bundleHash) {
        console.error('[route-cost] unsupported Metapi bundle, retaining local estimates')
        return result
      }
      let source = Buffer.from(result.source).toString('utf8')
      const anchor = 'await proxyAuthMiddleware(request2, reply);'
      const rank = 'void recordManagedKeyCostUsage(downstreamApiKeyId, estimatedCost);'
      const calls = /recordDownstreamCostUsage\(request2, (estimatedCost2?|0)\)(?! \{)/g
      if (source.split(anchor).length !== 2 || source.split(rank).length !== 2 ||
          source.match(calls)?.length !== 12) throw Error('unexpected proxy layout')
      source = source.replace(anchor, anchor + '\n    globalThis.__routeCost.start(request2, reply, getProxyAuthContext(request2));')
        .replace(calls, '(globalThis.__routeCost.issue(request2, $1, selected.channel.id), recordDownstreamCostUsage(request2, $1))')
        .replace(rank, '{ globalThis.__routeCost.issue(request2, estimatedCost, selected.channel.id); ' + rank + ' }')
      Object.defineProperty(globalThis, '__routeCost', {value: Object.freeze(receipts)})
      console.info('[route-cost] route cost callbacks active')
      return {...result, source}
    }
  })
}
