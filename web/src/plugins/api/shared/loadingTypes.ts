/** Loading indicators for initial loads and form submissions. */
export type LoadingMode = 'initial' | 'submit'

/**
 * Terminal states after a load attempt. These must not impersonate each other:
 * empty ≠ error, cancelled ≠ error/empty.
 */
export type LoadingTerminalState = 'success' | 'empty' | 'error' | 'cancelled'

export const DEFAULT_SHOW_AFTER_MS: Record<LoadingMode, number> = {
  initial: 200,
  submit: 0,
}

export const DEFAULT_MIN_VISIBLE_MS: Record<LoadingMode, number> = {
  initial: 300,
  submit: 0,
}

/** Default GET timeout for the shared loading layer only (not global api). */
export const DEFAULT_LOADING_TIMEOUT_MS = 15_000
