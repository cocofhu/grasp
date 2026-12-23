import { req } from '@/plugins/api/transport/httpCore'

/** Requests against the core API, with the core's credentials and error handling. */
export const featureHttp = {
  request: <T>(path: string, init?: RequestInit): Promise<T> => req<T>(path, init),
}
