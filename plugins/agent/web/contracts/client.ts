import { agentsClient } from '../api/agentsClient'
import { installationClient } from '../api/installationClient'

export const api = {
  ...agentsClient,
  ...installationClient,
}
