/// <reference types="vite/client" />
/// <reference types="vite-plugin-pwa/react" />

declare const __BUILD_TIME__: string;

interface ImportMetaEnv {
  /** Site base injected by the admin build; absent in the panel's own build. */
  readonly VITE_SITE_BASE_URL?: string;
}

declare module "monaco-editor/editor/editor.api.js" {
  export * from "monaco-editor";
}
