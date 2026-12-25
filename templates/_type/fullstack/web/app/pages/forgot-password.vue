<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

useHead({ title: "Forgot your password?" });

const { $api } = useNuxtApp();

const email = ref("");
const requestedEmail = ref<string>();
const heading = useTemplateRef("heading");

const { isSubmitting, error, submit } = useFormSubmission(async () => {
  await unwrap($api.POST("/api/v1/auth/password/forgot", { body: { email: email.value } }));
  requestedEmail.value = email.value.trim();
});

const emailError = computed(() =>
  rejectedFields(error.value).includes("email")
    ? "Enter a valid email address, such as name@example.com."
    : undefined,
);
const problem = computed(() =>
  error.value && !emailError.value ? describeApiError(error.value) : undefined,
);

function handleTryAgain(): void {
  requestedEmail.value = undefined;
}

// The control that had the focus is gone, so continue from the top of what replaced it.
watch(requestedEmail, () => heading.value?.focus(), { flush: "post" });
</script>

<template>
  <div class="mx-auto max-w-sm space-y-6">
    <h1 ref="heading" tabindex="-1" class="text-3xl font-semibold tracking-tight outline-none">
      {{ requestedEmail ? "Check your email" : "Forgot your password?" }}
    </h1>

    <!-- The API never says whether the account exists, so this must not suggest an answer either. -->
    <template v-if="requestedEmail">
      <div class="space-y-3">
        <p>
          If there is an account for
          <strong class="font-semibold wrap-anywhere">{{ requestedEmail }}</strong>, we have sent it
          a link to choose a new password. The link works once, for a limited time.
        </p>
        <p class="text-muted-foreground">
          Nothing after a few minutes? Check your spam folder and the spelling of the address.
        </p>
      </div>
      <Button size="lg" variant="outline" class="w-full" @click="handleTryAgain">Try again</Button>
    </template>

    <template v-else>
      <p class="text-muted-foreground">
        Enter the email address of your account. We will send you a link to choose a new password.
      </p>

      <Alert v-if="problem" variant="destructive">
        <CircleAlert aria-hidden="true" />
        <AlertDescription>{{ problem }}</AlertDescription>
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
        <Button
          type="submit"
          size="lg"
          class="w-full aria-disabled:opacity-50"
          :aria-disabled="isSubmitting"
        >
          {{ isSubmitting ? "Sending" : "Send reset link" }}
        </Button>
      </form>
    </template>

    <p class="text-sm">
      <NuxtLink to="/login" class="rounded-sm font-medium underline underline-offset-4">
        Back to sign in
      </NuxtLink>
    </p>
  </div>
</template>
