import { escapePath } from 'tinyglobby'

export function pluginCoverageGlobs(pluginRoot: string) {
  // Only the suffix is a glob. A checkout name such as "grasp (1)" is literal.
  const files = `${escapePath(pluginRoot)}/*/web/**/*`
  return { views: `${escapePath(pluginRoot)}/*/web/views/**`, include: `${files}.{ts,tsx,vue}`, exclude: `${files}.test.{ts,tsx}` }
}
