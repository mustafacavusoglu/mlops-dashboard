/**
 * A lookup table without a prototype: indexed by a value from the server or
 * the route, "constructor", "toString" or "__proto__" find nothing instead of
 * an inherited member.
 */
export const dict = <T extends Record<string, unknown>>(entries: T): T => Object.assign(Object.create(null) as T, entries)
