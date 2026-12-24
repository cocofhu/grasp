/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_API_BASE?: string
  readonly VITE_API_PROXY?: string
}

interface ImportMeta {
  readonly env: ImportMetaEnv
}

declare module '*.vue' {
  import type { DefineComponent } from 'vue'
  const component: DefineComponent<object, object, unknown>
  export default component
}

declare module '*.svg' {
  const src: string
  export default src
}

declare module 'virtual:grasp/error-ids' {
  const ids: Readonly<Record<string, string>>
  export default ids
}

declare module 'virtual:grasp/plugin-messages/*' {
  const messages: Record<string, Record<string, unknown>>
  export default messages
}

declare module 'virtual:grasp/error-messages/*' {
  const messages: { errors: Record<string, string | Record<string, string>> }
  export default messages
}
