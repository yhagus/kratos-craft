<script setup lang="ts">
import { CircleAlert } from "@lucide/vue";

/**
 * Sends a new verification link to `email`, or to an address the visitor enters when it is missing.
 * The slot says why to ask for one. The acknowledgment replaces it.
 */
const props = defineProps<{ email?: string }>();

const { $api } = useNuxtApp();

const enteredEmail = ref("");
const requestedEmail = ref<string>();
const container = useTemplateRef("container");

const { isSubmitting, error, submit } = useFormSubmission(async () => {
  const email = props.email ?? enteredEmail.value;
  await unwrap($api.POST("/api/v1/auth/email/resend", { body: { email } }));
  requestedEmail.value = email.trim();
});

const emailError = computed(() => describeEmailRejection(error.value));
const problem = computed(() =>
  error.value && !emailError.value ? describeApiError(error.value) : undefined,
);

function handleTryAgain(): void {
  requestedEmail.value = undefined;
}

// The control that had the focus is gone, so continue from the top of what replaced it.
watch(requestedEmail, () => container.value?.focus(), { flush: "post" });
</script>

<template>
  <div ref="container" tabindex="-1" class="space-y-4 outline-none">
    <!-- The API answers the same for every address, so this must not suggest that one is known. -->
    <template v-if="requestedEmail">
      <p>
        If <strong class="font-semibold wrap-anywhere">{{ requestedEmail }}</strong> still has to be
        verified, we have sent it a new link. Only the newest link works.
      </p>
      <p class="text-muted-foreground">
        Nothing after a few minutes? Check your spam folder and the spelling of the address.
      </p>
      <Button size="lg" variant="outline" class="w-full" @click="handleTryAgain">Try again</Button>
    </template>

    <template v-else>
      <slot />

      <Alert v-if="problem" variant="destructive">
        <CircleAlert aria-hidden="true" />
        <AlertDescription>{{ problem }}</AlertDescription>
      </Alert>

      <!-- The API validates the fields, so the browser's own messages are turned off. -->
      <form class="space-y-5" novalidate @submit.prevent="submit">
        <TextField
          v-if="email === undefined"
          v-model="enteredEmail"
          label="Email"
          type="email"
          name="email"
          autocomplete="username"
          :error="emailError"
        />
        <Button
          type="submit"
          size="lg"
          variant="outline"
          class="w-full aria-disabled:opacity-50"
          :aria-disabled="isSubmitting"
        >
          {{ isSubmitting ? "Sending" : "Send a new link" }}
        </Button>
      </form>
    </template>
  </div>
</template>
