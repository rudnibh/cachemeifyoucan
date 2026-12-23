import {defineConfig} from 'vite';
import react from '@vitejs/plugin-react';
import tailwind from '@tailwindcss/vite';
export default defineConfig({plugins:[react(),tailwind()],server:{proxy:{'/api':'http://127.0.0.1:8080','/metrics':'http://127.0.0.1:8080'}},build:{chunkSizeWarningLimit:1200,rollupOptions:{output:{manualChunks:{charts:['echarts'],graph:['@xyflow/react']}}}}});
