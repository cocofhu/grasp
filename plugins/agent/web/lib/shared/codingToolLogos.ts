import { codingToolIds, codingToolsById } from '@/plugins/api/shared/codingTools'

const assets = import.meta.glob<string>('../../assets/provider-logos/*.svg', {
  eager: true,
  query: '?url',
  import: 'default',
})

type CodingToolLogo = { key: string; label: string; asset: string }
const logos = new Map<string, CodingToolLogo>()

for (const id of codingToolIds) {
  const { logo, name } = codingToolsById[id]
  const mark = { key: logo, label: name, asset: assets[`../../assets/provider-logos/${logo}.svg`] }
  logos.set(id, mark)
  logos.set(logo, mark)
}

export function codingToolLogo(id: string): CodingToolLogo | undefined {
  return logos.get(id)
}
