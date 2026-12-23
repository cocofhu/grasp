import type { SessionAvatar } from '@/plugins/api/transport/apiTypes'

// All silhouettes share a 32-unit canvas and the same eye positions so that
// they remain legible when switching from the large preview to a tree row.
export const silhouettes = {
  circle: 'M16 1a15 15 0 1 0 0 30 15 15 0 1 0 0-30',
  cloud: 'M7 26C-2 25-2 13 4 10C4 3 12 0 17 4C24 0 30 5 29 12C35 20 28 29 22 27Q14 33 7 26Z',
  diamond: 'M12 3Q16-1 20 3L29 12Q33 16 29 20L20 29Q16 33 12 29L3 20Q-1 16 3 12Z',
  spark: 'M12 4Q16-3 20 4L23 9L28 12Q35 16 28 20L23 23L20 28Q16 35 12 28L9 23L4 20Q-3 16 4 12L9 9Z',
  clover: 'M16 5C25-3 35 7 27 16C35 25 25 35 16 27C7 35-3 25 5 16C-3 7 7-3 16 5Z',
  heart: 'M16 6C5-3-4 10 4 20Q9 26 13 29Q16 31 19 29Q23 26 28 20C36 10 27-3 16 6Z',
  bloom: 'M11 5Q16-3 21 5Q30 4 28 12Q35 17 28 22Q28 31 20 28Q14 35 10 28Q1 29 4 21Q-3 16 4 11Q2 3 11 5Z',
  drop: 'M11 4Q16-1 21 4C27 10 30 15 29 20A13 13 0 0 1 3 20C2 15 5 10 11 4Z',
  capsule: 'M12 4H20A12 12 0 0 1 20 28H12A12 12 0 0 1 12 4',
  triangle: 'M10 6Q16-2 22 6L30 21Q34 30 24 30H8Q-2 30 2 21Z',
  house: 'M12 3Q16 0 20 3L28 10Q30 12 30 16V25Q30 30 25 30H7Q2 30 2 25V16Q2 12 4 10Z',
  burst:
    'M13 3Q16-1 19 3L21 6L26 5Q30 5 29 9L28 13L31 17Q33 20 29 22L25 23L24 28Q23 32 19 30L16 28L13 30Q9 32 8 28L7 23L3 22Q-1 20 1 17L4 13L3 9Q2 5 6 5L11 6Z',
  hexagon: 'M13 2Q16 0 19 2L27 7Q30 9 30 12V20Q30 23 27 25L19 30Q16 32 13 30L5 25Q2 23 2 20V12Q2 9 5 7Z',
} satisfies Record<SessionAvatar['shape'], string>

export const palette = {
  ink: 'light-dark(#252733, #51566a)',
  clay: '#a46a40',
  red: '#f34055',
  orange: '#f57122',
  amber: '#ed9c0c',
  green: '#18b875',
  teal: '#0eb4ac',
  blue: '#2587fa',
  violet: '#8b5cf6',
  pink: '#eb4498',
  slate: '#8793a2',
} satisfies Record<SessionAvatar['color'], string>

export const shapes = Object.keys(silhouettes) as SessionAvatar['shape'][]
export const colors = Object.keys(palette) as SessionAvatar['color'][]

export function shuffleAvatar(current: SessionAvatar): SessionAvatar {
  const index = shapes.indexOf(current.shape) * colors.length + colors.indexOf(current.color)
  const count = shapes.length * colors.length
  const next = (index + 1 + Math.floor(Math.random() * (count - 1))) % count
  return { shape: shapes[Math.floor(next / colors.length)]!, color: colors[next % colors.length]! }
}
