/// <reference types="vitest/config" />

import { fileURLToPath } from 'node:url'
import vue from '@vitejs/plugin-vue'
import vueJsx from '@vitejs/plugin-vue-jsx'
import AutoImport from 'unplugin-auto-import/vite'
import Components from 'unplugin-vue-components/vite'
import { defineConfig, loadEnv } from 'vite'
import vuetify from 'vite-plugin-vuetify'
import { VitePWA } from 'vite-plugin-pwa'
import VueI18n from '@intlify/unplugin-vue-i18n/vite'
import { resolve } from 'node:path'
import { readFileSync } from 'node:fs'
import { responsiveInputCoreComponentNames } from './src/plugins/vuetify/responsiveInputNames'
import {
  createDevServiceWorkerCleanupPlugin,
  isPwaDevelopmentEnabled,
  shouldEnableDevServiceWorkerCleanup,
} from './scripts/pwa-development'

// 读取 package.json 获取版本号
const packageJson = JSON.parse(readFileSync('./package.json', 'utf-8'))
const buildTime = new Date().getTime().toString()
const isTestMode = (mode: string) => mode === 'test' || process.env.VITEST === 'true'

// https://vitejs.dev/config/
export default defineConfig(({ command, mode, isPreview }) => {
  const env = loadEnv(mode, __dirname, 'VITE_')
  const rawApiBase = (env.VITE_API_BASE_URL || '/api/v1/').trim()
  const trimmedPath = rawApiBase.split('/').filter(Boolean).join('/')
  const resolvedApiBase = /^https?:\/\//i.test(rawApiBase)
    ? (rawApiBase.endsWith('/') ? rawApiBase : `${rawApiBase}/`)
    : `/${trimmedPath}/`

  return {
    base: './',
    plugins: [
      shouldEnableDevServiceWorkerCleanup(command, mode, isPreview, process.env.npm_lifecycle_event) &&
        createDevServiceWorkerCleanupPlugin(),
      vue(),
      vueJsx(),
      vuetify({
        autoImport: {
          // 全局适配器保留原控件行为，避免模板局部导入绕过菜单生命周期及移动布局。
          ignore: ['VMenu', ...responsiveInputCoreComponentNames],
        },
        styles: {
          configFile: 'src/styles/variables/_vuetify.scss',
        },
      }),
      Components({
        dirs: ['src/@core/components'],
        dts: !isTestMode(mode),
      }),
      AutoImport({
        imports: ['vue', 'vue-router', '@vueuse/core', '@vueuse/math', 'pinia', 'vue-i18n'],
        vueTemplate: true,
        dts: !isTestMode(mode),
      }),
      VueI18n({
        include: [resolve(__dirname, 'src/locales/*.ts')],
      }),
      !isTestMode(mode) &&
        VitePWA({
          injectRegister: false,
          strategies: 'injectManifest',
          srcDir: 'src',
          filename: 'service-worker.ts',
          injectManifest: {
            rollupFormat: 'iife',
            maximumFileSizeToCacheInBytes: 10 * 1024 * 1024,
            globPatterns: ['**/*.{js,css,html,ico,png,svg,jpg,jpeg,webp,woff,woff2,ttf,otf,eot}'],
            // CJK split font slices are fetched lazily by unicode-range; never precache all rare glyph slices.
            globIgnores: [
              '**/Thin_*.woff2',
              '**/Light_*.woff2',
              '**/Regular_*.woff2',
              '**/Medium_*.woff2',
              '**/Semibold_*.woff2',
              '**/Bold_*.woff2',
              '**/Black_*.woff2',
            ],
          },
          devOptions: {
            enabled: isPwaDevelopmentEnabled(mode, process.env.npm_lifecycle_event),
            type: 'module',
          },
          manifest: {
            'name': 'YOMUSE',
            'short_name': 'YOMUSE',
            'description': 'YOMUSE - 私人云端影视自动化与网盘 STRM 中枢',
            'start_url': './',
            'scope': './',
            'display': 'standalone',
            'display_override': ['window-controls-overlay', 'standalone'],
            'lang': 'zh-CN',
            'dir': 'ltr',
            'categories': ['entertainment', 'multimedia', 'utilities'],
            'icons': [
              {
                'src': './android-chrome-192x192.png',
                'sizes': '192x192',
                'type': 'image/png',
                'purpose': 'any',
              },
              {
                'src': './android-chrome-192x192_maskable.png',
                'sizes': '192x192',
                'type': 'image/png',
                'purpose': 'maskable',
              },
              {
                'src': './android-chrome-512x512.png',
                'sizes': '512x512',
                'type': 'image/png',
                'purpose': 'any',
              },
              {
                'src': './android-chrome-512x512_maskable.png',
                'sizes': '512x512',
                'type': 'image/png',
                'purpose': 'maskable',
              },
              {
                'src': './pwa-1024x1024.png',
                'sizes': '1024x1024',
                'type': 'image/png',
                'purpose': 'any',
              },
              {
                'src': './pwa-1024x1024_maskable.png',
                'sizes': '1024x1024',
                'type': 'image/png',
                'purpose': 'maskable',
              },
            ],
            'theme_color': '#0B0D11',
            'background_color': '#0B0D11',
            'edge_side_panel': {
              'preferred_width': 320,
            },
            'launch_handler': {
              'client_mode': 'navigate-existing',
            },
            'handle_links': 'preferred',
            'id': 'yomuse-app',
            'shortcuts': [
              {
                'name': '推荐',
                'short_name': '推荐',
                'description': '查看推荐内容',
                'url': './recommend',
                'icons': [
                  {
                    'src': './sparkles-icon-192x192.png',
                    'sizes': '192x192',
                    'type': 'image/png',
                  },
                ],
              },
              {
                'name': '探索',
                'short_name': '探索',
                'description': '探索新内容',
                'url': './discover',
                'icons': [
                  {
                    'src': './clock-icon-192x192.png',
                    'sizes': '192x192',
                    'type': 'image/png',
                  },
                ],
              },
              {
                'name': 'STRM 管理',
                'short_name': 'STRM',
                'description': '网盘 STRM 生成与 302 诊断',
                'url': './strm',
                'icons': [
                  {
                    'src': './cog-icon-192x192.png',
                    'sizes': '192x192',
                    'type': 'image/png',
                  },
                ],
              },
            ],
            'screenshots': [
              {
                'src': './android-chrome-512x512.png',
                'sizes': '512x512',
                'type': 'image/png',
                'form_factor': 'wide',
                'label': 'YOMUSE 主界面',
              },
              {
                'src': './android-chrome-192x192.png',
                'sizes': '192x192',
                'type': 'image/png',
                'form_factor': 'narrow',
                'label': 'YOMUSE 移动端',
              },
            ],
            'protocol_handlers': [
              {
                'protocol': 'web+yomuse',
                'url': './?handler=%s',
              },
            ],
            'prefer_related_applications': false,
            'related_applications': [],
          },
        }),
    ],
    define: {
      'process.env': {},
      '__APP_VERSION__': JSON.stringify(`v${packageJson.version}`),
      '__BUILD_TIME__': JSON.stringify(buildTime),
      '__PWA_DEVELOPMENT__': JSON.stringify(isPwaDevelopmentEnabled(mode, process.env.npm_lifecycle_event)),
      ...(!isTestMode(mode) ? { 'import.meta.env.VITE_API_BASE_URL': JSON.stringify(resolvedApiBase) } : {}),
    },
    resolve: {
      alias: {
        '@': fileURLToPath(new URL('./src', import.meta.url)),
        '@core': fileURLToPath(new URL('./src/@core', import.meta.url)),
        '@layouts': fileURLToPath(new URL('./src/@layouts', import.meta.url)),
        '@images': fileURLToPath(new URL('./src/assets/images/', import.meta.url)),
        '@styles': fileURLToPath(new URL('./src/styles/', import.meta.url)),
        '@tests': fileURLToPath(new URL('./tests', import.meta.url)),
        '@configured-variables': fileURLToPath(new URL('./src/styles/variables/_template.scss', import.meta.url)),
        '@harmonyos-font': fileURLToPath(new URL('./node_modules/harmonyos-sans-sc-webfont-splitted/dist', import.meta.url)),
        'apexcharts': fileURLToPath(new URL('node_modules/apexcharts', import.meta.url)),
      },
    },
    build: {
      target: 'esnext',
      rollupOptions: {
        input: {
          main: resolve(__dirname, 'index.html'),
        },
      },
      minify: 'esbuild',
      chunkSizeWarningLimit: 5000,
      cssCodeSplit: false,
    },
    optimizeDeps: {
      exclude: ['vuetify'],
      entries: ['./src/**/*.vue'],
    },
    server: {
      proxy: {
        '/api/v1': {
          target: process.env.YOMUSE_DEV_PROXY_TARGET || process.env.YOMOVIE_DEV_PROXY_TARGET || 'http://localhost:8798',
          // 与正式 API 代理一致，保留后端生成同源媒体地址所需的原始 Host。
          changeOrigin: false,
          secure: false,
          cookieDomainRewrite: 'localhost',
          configure(proxy) {
            proxy.on('proxyReq', (proxyReq, _req, res) => {
              // 图片响应到达前客户端就可能断开，必须在上游请求阶段绑定清理。
              const cancelUpstream = () => {
                if (!res.writableFinished) proxyReq.destroy()
              }

              res.once('close', cancelUpstream)
              if (res.destroyed) cancelUpstream()
            })
          },
        },
      },
    },
    css: {
      preprocessorOptions: {
        sass: {
          api: 'modern-compiler',
          quietDeps: true,
        },
        scss: {
          api: 'modern-compiler',
          quietDeps: true,
        },
      },
    },
    test: {
      clearMocks: true,
      environment: 'jsdom',
      environmentOptions: {
        jsdom: {
          pretendToBeVisual: true,
          url: 'http://localhost/',
        },
      },
      include: ['src/**/__tests__/**/*.spec.ts', 'tests/config/**/*.spec.ts'],
      restoreMocks: true,
      server: {
        deps: {
          inline: ['vuetify'],
        },
      },
      setupFiles: ['./tests/setup.ts'],
      testTimeout: 60_000,
      // forks 在重型 spec 文件上比 threads 更快，避免 Vitest worker RPC 超时。
      pool: 'forks',
      maxWorkers: 2,
      minWorkers: 1,
      unstubGlobals: true,
      coverage: {
        include: [
          'src/pages/dashboard.vue',
          'src/pages/strm.vue',
          'src/pages/toolbox.vue',
          'src/views/strm/**/*.{ts,vue}',
          'src/views/toolbox/**/*.{ts,vue}',
          'src/stores/auth.ts',
          'src/stores/user.ts',
          'src/utils/permission.ts',
          'src/utils/storage.ts',
          'src/utils/requestOptimizer.ts',
          'src/utils/sseManager.ts',
          'src/utils/searchStream.ts',
        ],
        provider: 'v8',
        reporter: ['text', 'json-summary', 'html'],
        reportsDirectory: 'coverage',
      },
    },
  }
})
