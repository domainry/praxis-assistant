import { fileURLToPath, URL } from "node:url"
import { defineConfig, loadEnv } from "vite"
import react from "@vitejs/plugin-react"

// A disposable preview backend and Runtime use the same public paths. Development changes only
// this proxy target; product components and project-client.ts stay unchanged.
function apiForwarders(target: string | undefined) {
  if (!target) return undefined
  const runtimeOwnedPrefixes = [
    "/auth", "/agent", "/data-exchange", "/discovery", "/identity", "/integration",
    "/lifecycle", "/metadata", "/monitoring", "/notification", "/operations",
    "/organization", "/records", "/report", "/scheduler", "/uploads", "/workflow",
  ]
  return {
    "^/auth/(refresh|code/exchange|logout)$": { target, changeOrigin: true },
    "/recorder/browser-sso": { target, changeOrigin: true },
    "/api": {
      target,
      changeOrigin: true,
      rewrite: (path: string) => {
        const backendPath = path.replace(/^\/api/, "") || "/"
        return runtimeOwnedPrefixes.some((prefix) => backendPath === prefix || backendPath.startsWith(`${prefix}/`))
          ? backendPath
          : path
      },
    },
  }
}

export default defineConfig(({ mode }) => {
  const env = { ...loadEnv(mode, process.cwd(), "VITE_"), ...process.env }
  const proxy = apiForwarders(env.VITE_DOMAINRY_API_PROXY_TARGET)
  return {
    plugins: [react()],
    server: { proxy },
    preview: { proxy },
    resolve: {
      alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
    },
    // Only the product entry is scanned for pre-bundling; delivered packages
    // (for example under domainry/) are consumed through their declared entrypoints.
    optimizeDeps: { entries: ["index.html"] },
  }
})
