import colors from 'tailwindcss/colors'
import plugin from 'tailwindcss/plugin'
import tokens from './src/styles/designTokens.json' with { type: 'json' }

// The same pixel scales feed Tailwind, component CSS and non-DOM renderers.
function scaleVariables(name, scale, unit = 'px') {
  return Object.fromEntries(Object.entries(scale).map(([key, size]) => [`--${name}-${key}`, `${size}${unit}`]))
}

const fontSize = Object.fromEntries(Object.keys(tokens.fontSize).map(key => [
  /^\d/.test(key) ? `size-${key}` : key,
  `var(--font-size-${key})`,
]))
const radius = Object.fromEntries(Object.keys(tokens.radius).map(key => [key, `var(--radius-${key})`]))

/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,ts,js}', './e2e/**/*.{html,ts,vue,js}'],
  // The theme bootstrap sets this class on html before Vue mounts.
  safelist: ['light'],
  theme: {
    borderRadius: {
      none: '0px',
      ...radius,
      sm: radius.control,
      DEFAULT: radius.control,
      md: radius.control,
      lg: radius.card,
      xl: radius.shell,
      '2xl': radius.shell,
      '3xl': radius.shell,
    },
    extend: {
      // Tints used by status badges, hover feedback and the preview loading layer.
      opacity: { 6: '.06', 8: '.08', 18: '.18', 92: '.92' },
      fontSize,
      lineHeight: Object.fromEntries(Object.keys(tokens.lineHeight).map(key => [key, `var(--line-height-${key})`])),
      screens: {
        md: '768px',
      },
      colors: {
        'image-error': colors.red[300],
        'image-control': colors.gray[800],
        'usage-increase': colors.emerald[600],
        'usage-decrease': colors.amber[600],
        'usage-warning': colors.amber[500],
        terminal: tokens.terminal.background,
        'terminal-ink': tokens.terminal.foreground,
        'cache-hit': tokens.analytics.cacheHit,
        base: 'rgb(var(--c-base) / <alpha-value>)',
        surface: 'rgb(var(--c-surface) / <alpha-value>)',
        elevated: 'rgb(var(--c-elevated) / <alpha-value>)',
        overlay: 'rgb(var(--c-overlay) / <alpha-value>)',
        line: 'rgb(var(--c-line) / <alpha-value>)',
        'line-strong': 'rgb(var(--c-line-strong) / <alpha-value>)',
        txt: 'rgb(var(--c-txt) / <alpha-value>)',
        txt2: 'rgb(var(--c-txt2) / <alpha-value>)',
        txt3: 'rgb(var(--c-txt3) / <alpha-value>)',
        accent: 'rgb(var(--c-accent) / <alpha-value>)',
        'priority-high-mark': 'rgb(var(--c-priority-high-mark) / <alpha-value>)',
        'priority-high': 'rgb(var(--c-priority-high) / <alpha-value>)',
        'accent-2': 'rgb(var(--c-accent-2) / <alpha-value>)',
        'accent-hover': 'rgb(var(--c-accent-hover) / <alpha-value>)',
        'accent-dim': 'rgb(var(--c-accent-dim) / <alpha-value>)',
        ok: 'rgb(var(--c-ok) / <alpha-value>)',
        warn: 'rgb(var(--c-warn) / <alpha-value>)',
        err: 'rgb(var(--c-err) / <alpha-value>)',
        info: 'rgb(var(--c-info) / <alpha-value>)',
        // node type accents
        'n-input': '#94A3B8',
        'n-llm': '#A78BFA',
        'n-agent': '#60A5FA',
        'n-clarify': '#22D3EE',
        'n-gate': '#FBBF24',
        'n-ci': 'rgb(var(--c-node-ci) / <alpha-value>)',
        'n-branch': '#E879F9',
        'n-review': '#34D399',
        'n-artifact': '#F59E0B',
      },
      backgroundImage: {
        'login-glow': 'radial-gradient(ellipse 80% 60% at 50% 0%, rgb(var(--c-brand) / .08), transparent)',
      },
      fontFamily: {
        sans: ['Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
        mono: ['"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'monospace'],
      },
      boxShadow: {
        'agent-focus': 'inset 0 0 0 2px rgb(var(--c-indigo) / .35)',
        'accent-focus': '0 0 0 2px rgb(var(--c-brand) / .3)',
        'accent-outline': '0 0 0 1px rgb(var(--c-brand) / .3)',
        'accent-underline': 'inset 0 -2px 0 var(--color-accent, rgb(var(--c-brand)))',
        'preview-marker': '0 0 0 2px rgb(10 10 11)',
        'switch-thumb': '0 1px 3px rgb(0 0 0 / .35)',
        card: '0 1px 0 0 rgba(255,255,255,0.02) inset, 0 8px 24px -12px rgba(0,0,0,0.6)',
        drawer: '-16px 0 48px -24px rgba(0,0,0,0.8)',
        glow: '0 0 0 1px rgba(123,97,255,0.5), 0 0 24px -4px rgba(123,97,255,0.4)',
      },
      keyframes: {
        dash: { to: { 'stroke-dashoffset': '-16' } },
        pulseglow: {
          '0%,100%': { opacity: '0.6' },
          '50%': { opacity: '1' },
        },
      },
      animation: {
        dash: 'dash 0.6s linear infinite',
        pulseglow: 'pulseglow 1.6s ease-in-out infinite',
      },
    },
  },
  plugins: [
    plugin(({ addBase }) => addBase({
      ':root': {
        ...tokens.surfaceTheme.dark,
        ...scaleVariables('font-size', tokens.fontSize),
        ...scaleVariables('line-height', tokens.lineHeight, ''),
        ...scaleVariables('radius', tokens.radius),
      },
      'html.light': tokens.surfaceTheme.light,
    })),
  ],
}
