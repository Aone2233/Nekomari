// The theme owns `<site-base>assets/`: the flag set, the OS logos and the PWA
// icon are copied there from `public/` by the panel's own build. The admin
// bundle is built with base `/admin/` and `copyPublicDir` off, so its own
// BASE_URL cannot address them — panel smoke caught exactly that, as a 404 on
// `/admin/assets/flags/UN.svg` — and the site base is injected at build time.
const siteBase = import.meta.env.VITE_SITE_BASE_URL ?? import.meta.env.BASE_URL;

// Vite normalizes the base with a trailing slash, including for "./" builds.
export function publicAsset(path: string) {
  return `${siteBase}assets/${path}`;
}
