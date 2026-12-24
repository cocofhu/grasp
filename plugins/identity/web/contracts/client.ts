import { settingsClient } from '../api/settingsClient'
import { sshClient } from '../api/sshClient'

export { authApi } from '../api/auth'

export const api = {
  ...settingsClient,
  ...sshClient,
}
