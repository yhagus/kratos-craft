<script setup lang="ts">
import type { NuxtError } from "#app";

const props = defineProps<{ error: NuxtError }>();

const NOT_FOUND = 404;

const message = computed(() =>
  props.error.status === NOT_FOUND
    ? { title: "Page not found", detail: "Nothing exists at this address." }
    : { title: "Something went wrong", detail: "The page could not be shown. Try again later." },
);

useHead({ title: () => message.value.title });

function handleReturnToStart(): void {
  void clearError({ redirect: "/" });
}
</script>

<template>
  <NuxtLayout>
    <div class="space-y-4">
      <h1 class="text-3xl font-semibold tracking-tight">{{ message.title }}</h1>
      <p class="text-lg text-muted-foreground">{{ message.detail }}</p>
      <Button size="lg" class="mt-2" @click="handleReturnToStart">Go to the start page</Button>
    </div>
  </NuxtLayout>
</template>
