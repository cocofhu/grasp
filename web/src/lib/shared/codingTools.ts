import { backendOrder, tools } from '@/data/codingtools.generated.json'

export type CodingToolId = keyof typeof tools

export const codingToolsById = tools
export const codingToolIds = backendOrder as CodingToolId[]
