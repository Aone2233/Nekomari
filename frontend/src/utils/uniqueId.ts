let last = 0;

/**
 * Makes an ID that nothing else on this page has, to tell the items of a list apart.
 *
 * It counts. crypto.randomUUID is missing on plain HTTP, over which many panels are reached.
 * Anybody can guess the next ID: a key or a token belongs to randomKey.
 */
export function uniqueId(prefix: string): string {
  last += 1;
  return `${prefix}-${last}`;
}
