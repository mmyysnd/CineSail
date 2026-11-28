import { copyFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// 开发时后端的地址；scripts/dev.sh 会同时启动它。
const backend = 'http://127.0.0.1:7245'

// 构建产物目录由 Go 内嵌。
const outDir = fileURLToPath(new URL('../internal/webui/dist', import.meta.url))

// 构建会清空产物目录；仓库里靠这个占位文件保留目录，让没构建过前端时 Go 也能编译。
function finalizeAssets(): Plugin {
  return {
    name: 'cinesail:finalize-assets',
    apply: 'build',
    closeBundle() {
      writeFileSync(`${outDir}/.gitkeep`, '')
      copyFileSync(
        new URL('./node_modules/option-validator/LICENSE', import.meta.url),
        `${outDir}/licenses/option-validator.txt`,
      )
      copyFileSync(
        new URL('./node_modules/typescript/LICENSE.txt', import.meta.url),
        `${outDir}/licenses/Apache-2.0.txt`,
      )
    },
  }
}

export default defineConfig({
  plugins: [vue(), finalizeAssets()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    outDir,
    emptyOutDir: true,
    target: 'es2022',
    license: { fileName: 'licenses/frontend.txt' },
  },
  server: {
    // 固定用 IPv4 回环地址：有些系统上 localhost 只解析到 IPv6，会让部分工具连不上。
    host: '127.0.0.1',
    port: 5173,
    // 转给后端时保留浏览器看到的主机名：服务端会核对写操作的来源是否与主机名一致，
    // 改成后端的主机名的话，登录等操作会被当成跨站请求拒绝。
    proxy: {
      '/api': { target: backend, changeOrigin: false },
      '/plugins': { target: backend, changeOrigin: false },
    },
  },
  test: {
    environment: 'node',
    include: ['tests/unit/**/*.test.ts'],
  },
})
