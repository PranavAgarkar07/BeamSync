module.exports = {
  root: true,
  extends: ['eslint:recommended'],
  plugins: ['svelte3'],
  overrides: [{ files: ['*.svelte'], processor: 'svelte3/svelte3' }],
  env: { browser: true, node: true, es2022: true },
  parserOptions: { ecmaVersion: 'latest', sourceType: 'module' },
  rules: {
    // Props and callbacks are wired up by the parent component; the
    // svelte3 processor cannot always see the binding, so treat
    // exported-but-uncalled lets as informational rather than errors.
    'no-unused-vars': ['error', { argsIgnorePattern: '^_', varsIgnorePattern: '^_' }],
    'unused-export-let': 'off',
  },
};