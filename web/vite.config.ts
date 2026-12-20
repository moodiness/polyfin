import { fileURLToPath, URL } from 'node:url'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

const apiTarget = process.env.API_PROXY_TARGET || 'http://127.0.0.1:8096'

/**
 * The app uses regular icons everywhere except for the two bold marks in Checkbox.
 * Keep the regular drawings as well, since these icons also appear outside Checkbox.
 */
const boldIcons = new Set(['Check', 'Minus'])

function onlyIconWeights(): Plugin {
  return {
    name: 'polyfin-icon-weights',
    apply: 'build',
    transform(code, id) {
      const icon = /@phosphor-icons\/react\/dist\/defs\/(\w+)\.es\.js$/.exec(id)?.[1]
      if (!icon) return null
      const iconWeights = boldIcons.has(icon) ? ['regular', 'bold'] : ['regular']
      // A Map of [weight, drawing] entries, each starting on a line of its own.
      const start = code.indexOf('new Map([') + 'new Map(['.length
      const end = code.lastIndexOf('\n]);')
      const entries = code.slice(start, end).split(/,(?=\n {2}\[\n)/)
      const kept = entries.filter((entry) => iconWeights.includes(/"(\w+)"/.exec(entry)?.[1] ?? ''))
      if (start < 'new Map(['.length || end < 0 || kept.length !== iconWeights.length) {
        throw new Error(`${id}: not the icon weights' expected layout`)
      }
      return { code: code.slice(0, start) + kept.join(',') + code.slice(end), map: null }
    },
  }
}

export default defineConfig({
  base: '/admin/',
  plugins: [react(), tailwindcss(), onlyIconWeights()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  server: {
    proxy: {
      '/admin/api': { target: apiTarget, changeOrigin: false },
      '/healthz': { target: apiTarget, changeOrigin: false },
      '/readyz': { target: apiTarget, changeOrigin: false },
      // Posters and other artwork the pages show, served by the Jellyfin API.
      '/Items': { target: apiTarget, changeOrigin: false },
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    rolldownOptions: {
      // Serve React alongside the shell so the browser can reuse it across app updates.
      // Keep the remaining static imports together. Languages, pages and palette entries
      // load separately. Group icons shared by lazy pages to avoid a request per icon.
      output: {
        codeSplitting: {
          groups: [
            {
              name: 'react',
              test: /[\\/]node_modules[\\/](?:react|react-dom|scheduler)[\\/]/,
              priority: 10,
            },
            { name: 'shell', tags: ['$initial'] },
            { name: 'icons', test: /[\\/]@phosphor-icons[\\/]react[\\/]/, minShareCount: 2 },
          ],
        },
      },
    },
  },
})
