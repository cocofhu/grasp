import { getAuthState } from '@/lib/composables/useAuth'
import type { Run } from '@/lib/shared/types'

// Both run endpoints return workflowSession for session runs, even before
// the worker starts. Older records have no authenticated owner.
export function mayDeleteRun(run: Run) {
  return run.workflowSession ? run.workflowSession.canWrite === true : getAuthState().user?.isAdmin === true
}
