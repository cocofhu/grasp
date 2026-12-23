import { fmtDuration } from '@/plugins/api/shared/format'

/** Boot elapsed / step time label: `42s` under a minute, fmtDuration beyond. */
export function fmtBootSec(sec: number): string {
  return sec < 60 ? `${sec}s` : fmtDuration(sec)
}
