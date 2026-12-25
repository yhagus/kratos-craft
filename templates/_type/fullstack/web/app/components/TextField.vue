<script setup lang="ts">
// Other attributes, such as type, name and autocomplete, go to the input.
defineOptions({ inheritAttrs: false });

defineProps<{ label: string; error?: string }>();
const model = defineModel<string>({ required: true });

const id = useId();
const errorId = `${id}-error`;
</script>

<template>
  <div class="space-y-2">
    <Label :for="id">{{ label }}</Label>
    <Input
      v-bind="$attrs"
      :id="id"
      :model-value="model"
      :aria-invalid="Boolean(error)"
      :aria-describedby="error ? errorId : undefined"
      @update:model-value="model = String($event)"
    />
    <p v-if="error" :id="errorId" class="text-sm text-destructive">{{ error }}</p>
  </div>
</template>
