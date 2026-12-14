import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import path from 'node:path';

export default defineConfig({
    plugins: [react(), tailwindcss()],
    envPrefix: ['VITE_', 'REACT_APP_'],
    resolve: {
        alias: { '@': path.resolve(__dirname, './src') },
    },
    build: { outDir: '../build/studio', emptyOutDir: true, cssMinify: false },
    // Dev layout: studio on 3000, admin console on 3001, Go backend on 3002.
    server: { port: 3000, proxy: { '/api': 'http://localhost:3002', '/v1': 'http://localhost:3002', '/v1beta': 'http://localhost:3002' } },
});
