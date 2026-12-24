import { createHash } from 'node:crypto'
import { expect, it } from 'vitest'
import { ACP_BACKENDS } from '@/plugins/api/shared/regionPolicy'
import { CREDENTIAL_KINDS } from '../installation/credentialKinds'
import { BACKEND_AUTH_KEYS } from './backendAuthGuide'
import { launchCommand } from '../../contracts/cliModelView'
import { SECRET_ENV_KEYS } from './secretEnvKeys'

it('preserves the hand-written coding tool and credential projections', () => {
  const view = {
    backends: ACP_BACKENDS,
    credentials: CREDENTIAL_KINDS,
    authKeys: Object.entries(BACKEND_AUTH_KEYS),
    secretKeys: SECRET_ENV_KEYS,
    launches: [...ACP_BACKENDS.map(({ id }) => id), 'unknown', ' opencode ']
      .map((id) => [launchCommand(id, ''), launchCommand(id, 'example')]),
  }
  const digest = createHash('sha256').update(JSON.stringify(view)).digest('hex')
  expect(digest, JSON.stringify(view, null, 2)).toBe('c9395b929eb3feb629a9e96f3aaff48c90df43323a36a638273af85da4c76a4f')
})
