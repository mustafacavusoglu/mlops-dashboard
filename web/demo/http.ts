/** The demo server's small HTTP helpers (vite.config.ts and demo/*.ts); never in the build. */
import type { Connect } from 'vite'

const BODY_LIMIT = 64 * 1024

export const jsonReply = (res: import('node:http').ServerResponse) => (status: number, body?: unknown) => {
  res.statusCode = status
  if (body !== undefined) res.setHeader('Content-Type', 'application/json; charset=utf-8')
  res.end(body === undefined ? undefined : JSON.stringify(body))
}

/** A JSON body of at most 64 KiB, or the error reply. */
export function readBody(req: Connect.IncomingMessage, reply: ReturnType<typeof jsonReply>, then: (body: never) => void) {
  let body = ''
  let tooLarge = false
  req.on('data', (chunk: Buffer) => { body += chunk; if (body.length > BODY_LIMIT) tooLarge = true })
  req.on('end', () => {
    if (tooLarge) return reply(413, { error: 'gövde 64 KiB’tan büyük' })
    let parsed: unknown
    try { parsed = JSON.parse(body) } catch { return reply(400, { error: 'gövde JSON değil' }) }
    then(parsed as never)
  })
}
