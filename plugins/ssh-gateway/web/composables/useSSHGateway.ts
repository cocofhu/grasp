import { readonly, ref } from 'vue'
import { req } from '@/plugins/api/transport/httpCore'
import type { operations } from '@/plugins/api/schemas'

type SSHGatewayInfo = operations['getInstallationSshGateway']['responses'][200]['content']['application/json']
export type EnabledGateway = Extract<SSHGatewayInfo, { enabled: true }>

const info = ref<SSHGatewayInfo | null>(null)
let inflight: Promise<SSHGatewayInfo> | null = null

/** Share the lookup between the sandbox panel and the account key page. */
export function useSSHGateway() {
  function load(force = false): Promise<SSHGatewayInfo> {
    if (inflight) return inflight
    if (info.value && !force) return Promise.resolve(info.value)
    const request = req<SSHGatewayInfo>('/ssh-gateway')
      .catch((): SSHGatewayInfo => ({ enabled: false }))
      .then((value) => {
        if (inflight === request) {
          info.value = value
          inflight = null
        }
        return value
      })
    inflight = request
    return request
  }
  return { info: readonly(info), load }
}

/** A late response must not publish another account's permissions. */
export function clearSSHGateway() {
  info.value = null
  inflight = null
}
