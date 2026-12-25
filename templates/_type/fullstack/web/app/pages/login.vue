<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

definePageMeta({
  middleware: () => {
    if (useNuxtApp().$session.isSignedIn.value) return navigateTo("/dashboard");
  },
});
useHead({ title: "Sign in" });

const SESSION_END_NOTICES: Record<SessionEnd, string> = {
  "sign-out": "You are signed out.",
  "unconfirmed-sign-out":
    "You are signed out here, but the server did not confirm it, so your session may still be active. On a shared device, sign in and sign out again.",
  expired: "Your session has ended. Sign in again to continue.",
};

const COMPLETED_STEP_NOTICES: Record<SignInNotice, string> = {
  "password-reset": "Your password is changed. Sign in with the new one.",
};

const route = useRoute();
const { $session } = useNuxtApp();
const completedStep = useSignInNotice();

// Confirmed once: a later visit to this page is about something else.
onBeforeUnmount(() => {
  completedStep.value = undefined;
});

const email = ref("");
const password = ref("");

const { isSubmitting, error, submit } = useFormSubmission(async () => {
  await $session.signIn({ email: email.value, password: password.value });
  await navigateTo(readReturnPath(route.query.redirect), { replace: true });
});

const emailError = computed(() =>
  rejectedFields(error.value).includes("email")
    ? "Enter a valid email address, such as name@example.com."
    : undefined,
);
const passwordError = computed(() =>
  rejectedFields(error.value).includes("password")
    ? "Enter your password. It has at least 8 characters."
    : undefined,
);

const problem = computed(() => (error.value ? describeProblem(error.value) : undefined));
const notice = computed(() => {
  if (error.value) return undefined;
  if (completedStep.value) return COMPLETED_STEP_NOTICES[completedStep.value];

  const { value: endedBy } = $session.endedBy;
  return endedBy ? SESSION_END_NOTICES[endedBy] : undefined;
});

/** What to say above the form. Rejected fields carry their own message instead. */
function describeProblem(failure: unknown): string | undefined {
  if (!(failure instanceof ApiError)) return describeApiError(failure);

  switch (failure.errorCode) {
    case "VALIDATION_FAILED":
      return undefined;
    case "AUTH_INVALID_CREDENTIALS":
      return "The email or password is incorrect.";
    case "AUTH_EMAIL_NOT_VERIFIED":
      return "Verify your email address first. Open the link in the email we sent you, then sign in.";
    default:
      return describeApiError(failure);
  }
}
</script>

<template>
  <div class="mx-auto max-w-sm space-y-6">
    <h1 class="text-3xl font-semibold tracking-tight">Sign in</h1>

    <Alert v-if="problem" variant="destructive">
      <CircleAlert aria-hidden="true" />
      <AlertDescription>{{ problem }}</AlertDescription>
    </Alert>
    <Alert v-else-if="notice" role="status">
      <AlertDescription class="text-foreground">{{ notice }}</AlertDescription>
    </Alert>

    <!-- The API validates the fields, so the browser's own messages are turned off. -->
    <form class="space-y-5" novalidate @submit.prevent="submit">
      <TextField
        v-model="email"
        label="Email"
        type="email"
        name="email"
        autocomplete="username"
        :error="emailError"
      />
      <TextField
        v-model="password"
        label="Password"
        type="password"
        name="password"
        autocomplete="current-password"
        :error="passwordError"
      />
      <Button
        type="submit"
        size="lg"
        class="w-full aria-disabled:opacity-50"
        :aria-disabled="isSubmitting"
      >
        {{ isSubmitting ? "Signing in" : "Sign in" }}
      </Button>
    </form>

    <div class="flex flex-wrap justify-between gap-x-6 gap-y-3 text-sm">
      <NuxtLink to="/forgot-password" class="rounded-sm font-medium underline underline-offset-4">
        Forgot your password?
      </NuxtLink>
    </div>
  </div>
</template>
