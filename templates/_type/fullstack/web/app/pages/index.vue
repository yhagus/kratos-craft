<script setup lang="ts">
import { Activity, BookOpen } from "@lucide/vue";

const { apiBaseUrl } = useRuntimeConfig().public;

const editableFiles = [
  { path: "app/pages/index.vue", purpose: "This page. Replace it with your own." },
  { path: "app/layouts/default.vue", purpose: "The header and page width shared by every page." },
  { path: "app/assets/css/main.css", purpose: "Colors and corner radius, in light and dark." },
  { path: "nuxt.config.ts", purpose: "The application name and the default API address." },
];
</script>

<template>
  <div class="space-y-14">
    <section class="space-y-4">
      <h1 class="text-3xl font-semibold tracking-tight text-balance sm:text-4xl">
        Your web application is running
      </h1>
      <p class="max-w-prose text-lg text-pretty text-muted-foreground">
        It is a separate application from the API and talks to it over HTTP. Start the API too, then
        use the links below to check that it answers.
      </p>
    </section>

    <section aria-labelledby="api-heading" class="space-y-4">
      <h2 id="api-heading" class="text-xl font-semibold">API</h2>
      <p>
        This application uses the API at
        <code class="font-mono text-sm font-medium wrap-anywhere">{{ apiBaseUrl }}</code>
      </p>
      <div class="flex flex-col gap-3 sm:flex-row">
        <Button as-child size="lg">
          <a :href="`${apiBaseUrl}/docs`"
            ><BookOpen aria-hidden="true" />Read the API documentation</a
          >
        </Button>
        <Button as-child size="lg" variant="outline">
          <a :href="`${apiBaseUrl}/health`"><Activity aria-hidden="true" />Check API health</a>
        </Button>
      </div>
    </section>

    <section aria-labelledby="files-heading" class="space-y-4">
      <h2 id="files-heading" class="text-xl font-semibold">Where to make changes</h2>
      <dl class="divide-y border-y">
        <div
          v-for="file in editableFiles"
          :key="file.path"
          class="grid gap-1 py-4 sm:grid-cols-[16rem_1fr] sm:gap-6"
        >
          <dt class="font-mono text-sm leading-6 font-medium wrap-anywhere">{{ file.path }}</dt>
          <dd class="text-muted-foreground">{{ file.purpose }}</dd>
        </div>
      </dl>
    </section>
  </div>
</template>
