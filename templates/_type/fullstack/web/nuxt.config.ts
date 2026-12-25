import tailwindcss from "@tailwindcss/vite";

// Shown in the header and in every page title.
const appName = "Web application";

export default defineNuxtConfig({
  compatibilityDate: "2026-12-25",
  telemetry: false,
  devtools: { enabled: false },

  // The browser renders everything, so the build is a set of static files.
  ssr: false,

  devServer: { port: 3000 },

  runtimeConfig: {
    // Public values reach the browser. Never put a secret here.
    public: {
      appName,
      // Set NUXT_PUBLIC_API_BASE_URL to change it. No trailing slash.
      // The static build keeps the value it was built with.
      apiBaseUrl: "http://localhost:8000",
    },
  },

  app: {
    head: {
      title: appName,
      htmlAttrs: { lang: "en" },
      // An emailed link carries a token in its address. No request may repeat that address as its
      // referrer, so this comes before the first file that the page loads.
      meta: [{ name: "referrer", content: "strict-origin", tagPriority: 0 }],
      link: [{ rel: "icon", type: "image/svg+xml", href: "/favicon.svg" }],
      noscript: [
        { innerHTML: "This application needs JavaScript to run.", tagPosition: "bodyOpen" },
      ],
    },
  },

  css: ["~/assets/css/main.css"],
  vite: { plugins: [tailwindcss()] },

  // Check the types of the tests and scripts too. They run in Node.js, outside the application.
  typescript: {
    nodeTsConfig: {
      include: ["../tests/**/*.ts", "../scripts/**/*.ts", "../playwright.config.ts"],
      compilerOptions: { types: ["node"] },
    },
  },

  // Only .vue files are components, so the index.ts beside each shadcn-vue component is skipped.
  // Without a path prefix they keep their documented names: <Button>, not <UiButton>.
  components: [
    { path: "~/components/ui", pathPrefix: false, extensions: ["vue"] },
    { path: "~/components", extensions: ["vue"] },
  ],

  hooks: {
    // Build one HTML shell instead of a folder per page. A folder makes some static hosts redirect
    // to a trailing slash, which can drop the query string of an emailed link.
    "prerender:routes"({ routes }) {
      routes.clear();
    },
  },
});
