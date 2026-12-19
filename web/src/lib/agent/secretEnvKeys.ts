import { secretEnvKeys } from '@/data/codingtools.generated.json'

/** Env keys reserved for installation credentials, in their original filter order. */
export const SECRET_ENV_KEYS: readonly string[] = secretEnvKeys

const SECRET_SET = new Set<string>(SECRET_ENV_KEYS)

export function isSecretEnvKey(key: string): boolean {
  return SECRET_SET.has(key.trim())
}

export function stripSecretKeysFromRecord(env: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [k, v] of Object.entries(env)) {
    if (!isSecretEnvKey(k)) out[k] = v
  }
  return out
}

export function stripSecretKeysFromKV<T extends { k: string; v: string }>(env: T[]): T[] {
  return env.filter((e) => !isSecretEnvKey(e.k))
}
