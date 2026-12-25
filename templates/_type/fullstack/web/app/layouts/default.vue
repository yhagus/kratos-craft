<script setup lang="ts">
const { appName } = useRuntimeConfig().public;
const { isSignedIn } = useNuxtApp().$session;
</script>

<template>
  <div class="flex min-h-dvh flex-col">
    <a
      href="#main-content"
      class="sr-only rounded-md bg-primary text-sm font-medium text-primary-foreground focus:not-sr-only focus:absolute focus:top-3 focus:left-3 focus:z-10 focus:px-4 focus:py-2"
    >
      Skip to content
    </a>

    <header class="border-b">
      <div class="mx-auto flex h-14 w-full max-w-3xl items-center justify-between px-5 sm:px-8">
        <NuxtLink to="/" class="rounded-sm font-semibold">{{ appName }}</NuxtLink>
        <nav aria-label="Account" class="text-sm font-medium">
          <NuxtLink v-if="isSignedIn" to="/dashboard" class="rounded-sm hover:underline">
            Dashboard
          </NuxtLink>
          <NuxtLink v-else to="/login" class="rounded-sm hover:underline">Sign in</NuxtLink>
        </nav>
      </div>
    </header>

    <main
      id="main-content"
      tabindex="-1"
      class="mx-auto w-full max-w-3xl flex-1 px-5 py-12 outline-none sm:px-8 sm:py-20"
    >
      <slot />
    </main>
  </div>
</template>
