import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
    plugins: [react()],
    envPrefix: ['VITE_', 'REACT_APP_'],
    base: '/admin/',
    build: { outDir: '../build/admin', emptyOutDir: true, cssMinify: false },
    server: { port: 3001, proxy: { '/api': 'http://localhost:3002', '/v1': 'http://localhost:3002' } },
});
