interface FormSubmission {
  isSubmitting: Ref<boolean>;
  error: ShallowRef<unknown>;
  submit(event: Event): Promise<void>;
}

/**
 * Sends a form, one request at a time. `error` is whatever `send` threw last. After a failure, focus
 * moves to the first field marked `aria-invalid`.
 */
export function useFormSubmission(send: () => Promise<void>): FormSubmission {
  const isSubmitting = ref(false);
  const error = shallowRef<unknown>();

  async function submit(event: Event): Promise<void> {
    if (isSubmitting.value) return;
    const form = event.currentTarget;

    isSubmitting.value = true;
    error.value = undefined;
    try {
      await send();
    } catch (failure) {
      error.value = failure;
      await nextTick();
      if (form instanceof HTMLFormElement) focusFirstInvalidField(form);
    } finally {
      isSubmitting.value = false;
    }
  }

  return { isSubmitting, error, submit };
}

function focusFirstInvalidField(form: HTMLFormElement): void {
  form.querySelector<HTMLElement>("[aria-invalid='true']")?.focus();
}
