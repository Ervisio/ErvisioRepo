import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { resolve } from "node:path";
import { promisify } from "node:util";
import { brotliCompress, constants, gzip } from "node:zlib";
import react from "@vitejs/plugin-react";
import { defineConfig, type Plugin } from "vite";

const dist = resolve(import.meta.dirname, "dist");

// web/dist is embedded in the Go binary and must always contain .keep.
function keepFile(): Plugin {
  return {
    name: "keep-dist-placeholder",
    apply: "build",
    closeBundle() {
      writeFileSync(resolve(dist, ".keep"), "");
    },
  };
}

// Writes the best compression of every text asset beside it (name.js.br, name.js.gz): the server sends them as they
// are (internal/httpapi/spa.go) instead of leaving a proxy to compress the same bytes again, faster and worse, for
// each visitor. gzip is for plain HTTP, where browsers do not accept Brotli.
function precompress(): Plugin {
  const br = promisify(brotliCompress);
  const gz = promisify(gzip);
  return {
    name: "precompress-assets",
    apply: "build",
    async closeBundle() {
      const dir = resolve(dist, "assets");
      if (!existsSync(dir)) return; // the build failed: let its own error show
      await Promise.all(
        readdirSync(dir)
          .filter((f) => /\.(?:js|css|svg|json)$/.test(f))
          .map(async (f) => {
            const data = readFileSync(resolve(dir, f));
            if (data.length < 1024) return;
            const params = { [constants.BROTLI_PARAM_QUALITY]: constants.BROTLI_MAX_QUALITY, [constants.BROTLI_PARAM_SIZE_HINT]: data.length };
            const [b, g] = await Promise.all([br(data, { params }), gz(data, { level: 9 })]);
            if (b.length < data.length) writeFileSync(resolve(dir, `${f}.br`), b);
            if (g.length < data.length) writeFileSync(resolve(dir, `${f}.gz`), g);
          }),
      );
    },
  };
}

const backend = "http://127.0.0.1:3400";

export default defineConfig({
  plugins: [react(), keepFile(), precompress()],
  // The Go server replaces this placeholder with a fresh nonce per response and allows it in the
  // CSP style-src, so that the <style> tags injected at runtime by Radix (scroll lock, select
  // viewport) are applied without 'unsafe-inline'. See internal/httpapi/spa.go.
  html: { cspNonce: "__EREPO_CSP_NONCE__" },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    // Read by the server to preload the scripts of a page (internal/httpapi/spapages.go).
    manifest: true,
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            // The libraries every page needs, apart from our code: their file keeps its name, and stays in the
            // browser cache, across the releases that do not update them.
            { name: "vendor", test: /node_modules[\\/](?:react|react-dom|scheduler|@tanstack|@radix-ui|@floating-ui|react-remove-scroll|react-remove-scroll-bar|react-style-singleton|use-callback-ref|use-sidecar|aria-hidden|get-nonce|tslib|use-sync-external-store)[\\/]/ },
          ],
        },
      },
    },
  },
  server: {
    port: 5173,
    proxy: { "/api": backend, "/avatars": backend, "/auth/oidc": backend, "/login/device/code": backend, "/login/oauth": backend, "/healthz": backend, "/readyz": backend },
  },
});
