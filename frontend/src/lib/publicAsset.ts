// Vite normalizes the base with a trailing slash, including for "./" builds.
export function publicAsset(path: string) {
  return `${import.meta.env.BASE_URL}assets/${path}`;
}
