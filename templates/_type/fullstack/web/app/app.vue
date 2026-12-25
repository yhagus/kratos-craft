<script setup lang="ts">
const { appName } = useRuntimeConfig().public;

useHead({
  titleTemplate: (pageTitle) =>
    pageTitle && pageTitle !== appName ? `${pageTitle} - ${appName}` : appName,
});
</script>

<template>
  <NuxtRouteAnnouncer />
  <NuxtLayout>
    <NuxtPage />
  </NuxtLayout>
</template>
