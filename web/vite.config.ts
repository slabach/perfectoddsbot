import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    outDir: '../api/dist',
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    allowedHosts: true,
    proxy: {
      '/api': { target: 'http://localhost:8080', xfwd: true },
      '/auth': { target: 'http://localhost:8080', xfwd: true },
      '/health': { target: 'http://localhost:8080', xfwd: true },
    },
  },
});
