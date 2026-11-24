import { writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import vue from '@vitejs/plugin-vue'
import type { Plugin } from 'vite'
import { defineConfig } from 'vitest/config'

// 开发时后端的地址；scripts/dev.sh 会同时启动它。
const backend = 'http://127.0.0.1:7245'

// 构建产物目录由 Go 内嵌。
const outDir = fileURLToPath(new URL('../internal/webui/dist', import.meta.url))

// 构建会清空产物目录；仓库里靠这个占位文件保留目录，让没构建过前端时 Go 也能编译。
function keepOutDir(): Plugin {
  return {
    name: 'cinesail:keep-out-dir',
    apply: 'build',
    closeBundle() {
      writeFileSync(`${outDir}/.gitkeep`, '')
    },
  }
}

export default defineConfig({
  plugins: [vue(), keepOutDir()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    outDir,
    emptyOutDir: true,
    target: 'es2022',
  },
  server: {
    // 固定用 IPv4 回环地址：有些系统上 localhost 只解析到 IPv6，会让部分工具连不上。
    host: '127.0.0.1',
    port: 5173,
    proxy: {
      '/api': backend,
      '/plugins': backend,
    },
  },
  test: {
    environment: 'node',
    include: ['tests/unit/**/*.test.ts'],
  },
})
