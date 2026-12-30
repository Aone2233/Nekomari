const CHARACTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";

// 62 characters do not fit evenly into the 256 values of a byte. The 8 values left over would
// make the first 8 characters more likely than the rest, so they are thrown away.
const USABLE_VALUES = 256 - (256 % CHARACTERS.length);

/**
 * Makes a key of letters and digits that nobody can predict.
 *
 * Throws in a browser without Web Crypto. Math.random must not stand in for it: whoever has
 * seen enough of its values can work out the next ones.
 */
export function randomKey(length: number): string {
  if (typeof globalThis.crypto?.getRandomValues !== "function") {
    throw new Error("Web Crypto is not available");
  }
  let key = "";
  while (key.length < length) {
    for (const value of crypto.getRandomValues(new Uint8Array(length - key.length))) {
      if (value < USABLE_VALUES) key += CHARACTERS[value % CHARACTERS.length];
    }
  }
  return key;
}
