import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { defineConfig, loadEnv } from 'vite';
import type { ProxyOptions } from 'vite';

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'VITE_');
  const target = env.VITE_BACKEND_URL || 'http://localhost:8080';
  // This local proxy behaves like the same-origin Nginx entry point.
  const allowedOrigin = new URL(target).origin;
  const proxy: Record<string, ProxyOptions> = {
    '/api': {
      target,
      changeOrigin: true,
      configure(server) {
        server.on('proxyReq', (request) => {
          if (request.hasHeader('origin')) request.setHeader('origin', allowedOrigin);
        });
      },
    },
    '/ws': {
      target,
      ws: true,
      changeOrigin: true,
      rewriteWsOrigin: true,
    },
  };
  return {
    plugins: [react(), tailwindcss()],
    server: { proxy, port: Number(env.VITE_PORT || 5173), strictPort: true },
    preview: { proxy },
  };
});
