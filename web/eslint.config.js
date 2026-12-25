import js from '@eslint/js'
import globals from 'globals'
import reactHooks from 'eslint-plugin-react-hooks'
import reactRefresh from 'eslint-plugin-react-refresh'
import tseslint from 'typescript-eslint'
import { defineConfig, globalIgnores } from 'eslint/config'

export default defineConfig([
  globalIgnores(['dist', 'dist-receiver', 'dist-tizen', 'dist-webos', 'dist-vega', 'src/api/schema.d.ts']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      ecmaVersion: 2022,
      globals: globals.browser,
    },
  },
  {
    // The web app is opened on plain http:// LAN addresses, which are not
    // secure contexts, and the oldest TVs run Chromium 85.
    files: ['src/**/*.{ts,tsx}', 'tv/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-properties': ['error', {
        object: 'crypto',
        property: 'randomUUID',
        message: 'Needs a secure context (HTTPS or localhost): use randomId from src/lib/randomId.ts.',
      }],
    },
  },
])
