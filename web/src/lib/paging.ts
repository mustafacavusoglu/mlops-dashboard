/** One page of a list: the rows on it and where it is ("1–25 / 312"). Pages count from 0; an out-of-range page is clamped. */
export function pageOf<T>(rows: T[], page: number, size: number) {
  const pages = Math.max(1, Math.ceil(rows.length / size))
  const current = Math.min(Math.max(0, Math.floor(page) || 0), pages - 1)
  const start = current * size
  const shown = rows.slice(start, start + size)
  return { rows: shown, page: current, pages, from: rows.length ? start + 1 : 0, to: start + shown.length, total: rows.length }
}

export const PAGE_SIZE = 25
