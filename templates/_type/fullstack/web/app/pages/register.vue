<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

definePageMeta({
  middleware: () => {
    if (useNuxtApp().$session.isSignedIn.value) return navigateTo("/dashboard");
  },
});

const { $api, $session } = useNuxtApp();
const signInNotice = useSignInNotice();

const name = ref("");
const email = ref("");
const password = ref("");
const isCreated = ref(false);
const heading = useTemplateRef("heading");

const { isSubmitting, error, submit } = useFormSubmission(async () => {
  await unwrap(
    $api.POST("/api/v1/auth/register", {
      body: { name: name.value, email: email.value, password: password.value },
    }),
  );

  // Another tab may have signed in since this page opened. The new account does not replace that
  // session, and the sign-in page is only for visitors without one.
  if ($session.isSignedIn.value) {
    isCreated.value = true;
    return;
  }
  signInNotice.value = "account-created";
  await navigateTo("/login", { replace: true });
});

const nameError = computed(() =>
  rejectedFields(error.value).includes("name") ? "Enter your name." : undefined,
);
const emailError = computed(() =>
  isEmailTaken(error.value)
    ? "An account with this email address already exists. Sign in, or enter another address."
    : describeEmailRejection(error.value),
);
const passwordError = computed(() =>
  rejectedFields(error.value).includes("password")
    ? "Choose a password of 8 to 128 characters."
    : undefined,
);

const problem = computed(() => {
  const hasFieldError = nameError.value || emailError.value || passwordError.value;
  return error.value && !hasFieldError ? describeApiError(error.value) : undefined;
});

const title = computed(() => (isCreated.value ? "Your account is created" : "Create an account"));
useHead({ title });

// The form that had the focus is gone, so continue from the top of what replaced it.
watch(isCreated, () => heading.value?.focus(), { flush: "post" });

function isEmailTaken(failure: unknown): boolean {
  return failure instanceof ApiError && failure.errorCode === "USER_EMAIL_TAKEN";
}
</script>

<template>
  <div class="mx-auto max-w-sm space-y-6">
    <h1 ref="heading" tabindex="-1" class="text-3xl font-semibold tracking-tight outline-none">
      {{ title }}
    </h1>

    <template v-if="isCreated">
      <p>
        You are still signed in to another account. To use the new one, sign out on the dashboard,
        then sign in. If its email address has to be verified first, we have sent it a link.
      </p>
      <Button as-child size="lg" class="w-full">
        <NuxtLink to="/dashboard">Go to the dashboard</NuxtLink>
      </Button>
    </template>

    <template v-else>
      <Alert v-if="problem" variant="destructive">
        <CircleAlert aria-hidden="true" />
        <AlertDescription>{{ problem }}</AlertDescription>
      </Alert>

      <!-- The API validates the fields, so the browser's own messages are turned off. -->
      <form class="space-y-5" novalidate @submit.prevent="submit">
        <TextField v-model="name" label="Name" name="name" autocomplete="name" :error="nameError" />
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
          name="new-password"
          autocomplete="new-password"
          hint="Use 8 to 128 characters."
          :error="passwordError"
        />
        <Button
          type="submit"
          size="lg"
          class="w-full aria-disabled:opacity-50"
          :aria-disabled="isSubmitting"
        >
          {{ isSubmitting ? "Creating account" : "Create account" }}
        </Button>
      </form>

      <div class="flex flex-wrap justify-between gap-x-6 gap-y-3 text-sm">
        <NuxtLink to="/login" class="rounded-sm font-medium underline underline-offset-4">
          Sign in instead
        </NuxtLink>
        <NuxtLink to="/forgot-password" class="rounded-sm font-medium underline underline-offset-4">
          Forgot your password?
        </NuxtLink>
      </div>
    </template>
  </div>
</template>
