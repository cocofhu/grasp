// Node palette definitions for the workflow editor. The three node types match
// server/internal/nodereg; agent node products and outlets follow the chosen
// Agent's capabilities (see web/src/lib/workflow/).

import type { NodeType, NodeTypeDef } from '@/lib/shared/types'

export type RegisteredNodeType = 'input' | 'agent' | 'output'
// An imported or historical graph can still contain an unregistered type.
export type NodeDefinitions = Record<RegisteredNodeType, NodeTypeDef> & Partial<Record<NodeType, NodeTypeDef>>
export const NODE_DEFS: NodeDefinitions = {
  input: {
    type: 'input',
    label: 'nodes.input.label',
    desc: 'nodes.input.desc',
    icon: 'input',
    color: 'text-n-input',
    category: 'nodes.categories.control',
    fields: [
      { key: 'variables', label: 'nodes.input.fields.variables.label', type: 'variables' },
    ],
    outputs: [{ key: 'validated', desc: 'nodes.input.outputs.validated.desc' }],
    defaults: {
      variables: [
        { name: 'feature', type: 'paragraph', value: '', desc: 'nodes.input.defaults.featureDesc', ask: true, required: true, editable: true },
      ],
    },
  },
  output: {
    type: 'output',
    label: 'nodes.output.label',
    desc: 'nodes.output.desc',
    icon: 'output',
    color: 'text-n-input',
    category: 'nodes.categories.control',
    fields: [
      { key: 'results', label: 'nodes.output.fields.results.label', type: 'output_sources', help: 'nodes.output.fields.results.help', optional: true },
    ],
    outputs: [
      { key: 'outputCards', desc: 'nodes.output.outputs.outputCards.desc' },
      { key: 'results', desc: 'nodes.output.outputs.results.desc' },
    ],
    defaults: {},
  },
  agent: {
    type: 'agent',
    label: 'nodes.agent.label',
    desc: 'nodes.agent.desc',
    icon: 'robot',
    color: 'text-n-llm',
    category: 'nodes.categories.agent',
    fields: [
      { key: 'agent_profile', label: 'nodes.agent.fields.agent_profile.label', type: 'select' },
      { key: 'prompt', label: 'nodes.agent.fields.prompt.label', type: 'prompt', placeholder: 'nodes.agent.fields.prompt.placeholder' },
      { key: 'timeout', label: 'nodes.agent.fields.timeout.label', type: 'duration', optional: true },
    ],
    outputs: [
      { key: 'content', desc: 'nodes.agent.outputs.content.desc' },
      { key: 'narration_summary', desc: 'nodes.agent.outputs.narration_summary.desc' },
      { key: 'branch', desc: 'nodes.agent.outputs.branch.desc' },
      { key: 'commit_sha', desc: 'nodes.agent.outputs.commit_sha.desc' },
      { key: 'pushed', desc: 'nodes.agent.outputs.pushed.desc' },
      { key: 'changed_files', desc: 'nodes.agent.outputs.changed_files.desc' },
      { key: 'diff_stat', desc: 'nodes.agent.outputs.diff_stat.desc' },
    ],
    defaults: { agent_profile: '', prompt: '' },
    help: 'nodes.agent.help',
  },
}

const NODE_HUE: Record<NodeType, number> = {
  input: 2,
  output: 5,
  set_var: 7,
  branch: 8,
  agent: 1,
  human_gate: 6,
}

/** Theme-aware accent for a node type (`--c-hue-*` tokens); unknown types use the agent hue. */
export function nodeColor(type: NodeType | string, alpha?: number): string {
  const v = `var(--c-hue-${NODE_HUE[type as NodeType] ?? NODE_HUE.agent})`
  return alpha == null ? `rgb(${v})` : `rgb(${v} / ${alpha})`
}
