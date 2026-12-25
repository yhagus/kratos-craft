<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

definePageMeta({ requiresSession: true });
useHead({ title: "Dashboard" });

const { $session } = useNuxtApp();
const { data: profile, error, refresh } = useProfile();

const isSigningOut = ref(false);

// The route guard leaves this page once the session has ended.
async function handleSignOut(): Promise<void> {
  if (isSigningOut.value) return;
  isSigningOut.value = true;
  await $session.signOut();
}

const details = computed(() => {
  if (!profile.value) return [];
  const { name, email, emailVerified, roles, createdAt } = profile.value;

  return [
    { term: "Name", description: name },
    { term: "Email", description: email },
    { term: "Email verified", description: emailVerified ? "Yes" : "No" },
    { term: "Roles", description: roles.map((role) => role.name).join(", ") || "None" },
    {
      term: "Member since",
      description: new Date(createdAt).toLocaleDateString("en", { dateStyle: "long" }),
    },
  ];
});
</script>

<template>
  <div class="space-y-8">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <h1 class="text-3xl font-semibold tracking-tight">Dashboard</h1>
      <Button
        variant="outline"
        class="aria-disabled:opacity-50"
        :aria-disabled="isSigningOut"
        @click="handleSignOut"
      >
        {{ isSigningOut ? "Signing out" : "Sign out" }}
      </Button>
    </div>

    <section aria-labelledby="profile-heading" class="space-y-4">
      <h2 id="profile-heading" class="text-xl font-semibold">Your profile</h2>

      <template v-if="error">
        <Alert variant="destructive">
          <CircleAlert aria-hidden="true" />
          <AlertDescription>{{ describeApiError(error.cause) }}</AlertDescription>
        </Alert>
        <Button @click="refresh()">Try again</Button>
      </template>

      <dl v-else-if="profile" class="divide-y border-y">
        <div
          v-for="{ term, description } in details"
          :key="term"
          class="grid gap-1 py-4 sm:grid-cols-[12rem_1fr] sm:gap-6"
        >
          <dt class="text-muted-foreground">{{ term }}</dt>
          <dd class="font-medium wrap-anywhere">{{ description }}</dd>
        </div>
      </dl>

      <p v-else role="status" class="text-muted-foreground">Loading your profile</p>
    </section>
  </div>
</template>
