<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

definePageMeta({ middleware: "emailed-token" });

const { $api, $session } = useNuxtApp();
const signInNotice = useSignInNotice();

// Stays here after a failure, so the visitor can try again.
const token = takeEmailedToken();
const isVerified = ref(false);
const heading = useTemplateRef("heading");

// Waits for the visitor instead of verifying on load: mail scanners open links too. One could use up
// the link, or confirm an address that somebody else registered with.
const { isSubmitting, error, submit } = useFormSubmission(async () => {
  if (!token) return;
  await unwrap($api.POST("/api/v1/auth/email/verify", { body: { token } }));

  // The session in this browser may belong to another account, and the sign-in page is only for
  // visitors without one. Verifying an address is no reason to end it.
  if ($session.isSignedIn.value) {
    isVerified.value = true;
    return;
  }
  signInNotice.value = "email-verified";
  await navigateTo("/login", { replace: true });
});

const isLinkRefused = computed(
  () => error.value instanceof ApiError && error.value.errorCode === "AUTH_INVALID_TOKEN",
);
const linkProblem = computed(() => {
  if (!token) {
    return {
      title: "Open your verification link again",
      detail:
        "This page needs the link from your email, and reloading the page discards it. Open the link again, or enter your email address for a new one.",
    };
  }
  // Also the answer to a second attempt when the first one worked but its response got lost.
  if (isLinkRefused.value) {
    return {
      title: "This link no longer works",
      detail:
        "It may have been used already, have expired or have been replaced by a newer link. If you already verified your address, sign in. Otherwise, enter your email address for a new link.",
    };
  }
  return undefined;
});

const problem = computed(() => (error.value ? describeApiError(error.value) : undefined));
const title = computed(() => {
  if (isVerified.value) return "Your email address is verified";
  return linkProblem.value?.title ?? "Verify your email address";
});
useHead({ title });

// The button that had the focus is gone, so continue from the top of what replaced it.
watch([isLinkRefused, isVerified], () => heading.value?.focus(), { flush: "post" });
</script>

<template>
  <div class="mx-auto max-w-sm space-y-6">
    <h1 ref="heading" tabindex="-1" class="text-3xl font-semibold tracking-tight outline-none">
      {{ title }}
    </h1>

    <template v-if="isVerified">
      <p>You are signed in already. To use a different account, sign out on the dashboard first.</p>
      <Button as-child size="lg" class="w-full">
        <NuxtLink to="/dashboard">Go to the dashboard</NuxtLink>
      </Button>
    </template>

    <template v-else-if="linkProblem">
      <ResendVerification>
        <p>{{ linkProblem.detail }}</p>
      </ResendVerification>
      <p class="text-sm">
        <NuxtLink to="/login" class="rounded-sm font-medium underline underline-offset-4">
          Back to sign in
        </NuxtLink>
      </p>
    </template>

    <template v-else>
      <p>
        Confirm that you created an account with this email address. If you did not, close this
        page.
      </p>

      <Alert v-if="problem" variant="destructive">
        <CircleAlert aria-hidden="true" />
        <AlertDescription>{{ problem }}</AlertDescription>
      </Alert>

      <form @submit.prevent="submit">
        <Button
          type="submit"
          size="lg"
          class="w-full aria-disabled:opacity-50"
          :aria-disabled="isSubmitting"
        >
          {{ isSubmitting ? "Verifying" : "Verify email address" }}
        </Button>
      </form>
    </template>
  </div>
</template>
