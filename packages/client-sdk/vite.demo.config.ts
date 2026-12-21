import { defineConfig } from 'vite';

export default defineConfig({
  root: 'demo',
  base: './',
  build: { outDir: '../dist-demo', emptyOutDir: true },
  server: { port: 5180, strictPort: true },
  preview: { port: 4180, strictPort: true },
});
