import { defineWebPlugin } from '@/plugins/api/web'
import SSHKeyNotice from './components/SSHKeyNotice.vue'
import SandboxConnection from './components/SandboxConnection.vue'
import ConnectionCount from './components/ConnectionCount.vue'
import { clearSSHGateway } from './composables/useSSHGateway'

export default defineWebPlugin({
  onSignOut: clearSSHGateway,
  widgets: [
    { id: 'ssh-gateway.keys', target: 'identity.sshKeys', order: 10, component: SSHKeyNotice },
    { id: 'ssh-gateway.connect', target: 'sandbox.connect', order: 10, component: SandboxConnection },
    { id: 'ssh-gateway.connections', target: 'sandbox.connections', order: 10, component: ConnectionCount },
  ],
})
