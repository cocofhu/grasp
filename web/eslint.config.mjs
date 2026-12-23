import pluginVue from 'eslint-plugin-vue'
import { defineConfigWithVueTs, vueTsConfigs } from '@vue/eslint-config-typescript'
import { featurePluginBoundary } from './scripts/eslint-feature-plugins.mjs'

function requireRegistry(components, registry) {
  const source = String.raw`(^|\u002f)(${components.join('|')})(\.vue)?$`
  const message = `Use the ${registry} to select this component.`
  return {
    'no-restricted-imports': ['error', { patterns: [{ regex: source, message }] }],
    'no-restricted-syntax': [
      'error',
      { selector: `ImportExpression > Literal.source[value=/${source}/]`, message },
      { selector: `ImportExpression > TemplateLiteral.source > TemplateElement[value.cooked=/${source}/]`, message },
    ],
  }
}

// First-pass: essential Vue + recommended TS (not type-aware). High-noise
// rules are off so CI can gate on errors without a huge backlog.
export default defineConfigWithVueTs(
  {
    ignores: ['dist/**', 'coverage/**', 'e2e/**', 'node_modules/**'],
  },
  pluginVue.configs['flat/essential'],
  vueTsConfigs.recommended,
  {
    plugins: { 'grasp-features': { rules: { boundary: featurePluginBoundary } } },
    rules: { 'grasp-features/boundary': 'error' },
  },
  {
    rules: {
      '@typescript-eslint/no-explicit-any': 'off',
      '@typescript-eslint/no-unused-vars': 'off',
      '@typescript-eslint/no-this-alias': 'off',
      'vue/multi-word-component-names': 'off',
      'vue/no-mutating-props': 'off',
    },
  },
  {
    files: ['plugins/conversation/web/components/chat/ConversationWorkspace.vue'],
    rules: requireRegistry(
      [
        'WorkspaceChangesEntry',
        'SandboxInfoButton',
        'ArtifactUnreadMark',
        'ConversationPanelToggle',
        'ConversationPanelContent',
        'ReactArtifactStage',
      ],
      'conversation toolbar and panel registries',
    ),
  },
  {
    files: ['plugins/artifact/web/components/conversation/ArtifactPreview.vue'],
    rules: requireRegistry(
      [
        'ArtifactEmptyPreview',
        'ArtifactFilePreview',
        'ArtifactJsonPreview',
        'ArtifactMarkdownPreview',
        'HtmlPreview',
        'StructuredArtifactView',
      ],
      'artifact preview registry',
    ),
  },
  // Dead-symbol anti-churn: warn only under src/lib (not views). Keep as warn —
  // do not promote to error or enable for views/knip.
  {
    files: ['src/lib/**/*.{ts,vue}', 'plugins/*/web/lib/**/*.{ts,vue}', 'plugins/*/web/contracts/**/*.ts'],
    rules: {
      '@typescript-eslint/no-unused-vars': [
        'warn',
        {
          argsIgnorePattern: '^_',
          varsIgnorePattern: '^_',
          caughtErrorsIgnorePattern: '^_',
        },
      ],
    },
  },
)
