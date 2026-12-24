import { defineConfig } from 'vite';
// Vite otherwise rejects malformed encoded pathnames before the SPA can display its route error.
export default defineConfig({ server: { proxy: { '/api': { target: 'http://127.0.0.1:8081', changeOrigin: false, ws: true } } }, plugins: [{ name: 'malformed-spa-route', configureServer(server) {
  server.middlewares.use((req, _res, next) => {
    if (req.method === 'GET' && req.headers.accept?.includes('text/html') && req.url?.startsWith('/initiatives/')) {
      try { decodeURIComponent(req.url.split('?')[0]); } catch { req.url = '/index.html'; }
    }
    next();
  });
}}] });
