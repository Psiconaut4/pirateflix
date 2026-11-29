<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { imageUrl } from '../util/images'
import type { ImageSize } from '../util/images'

const props = defineProps<{ path: string | null | undefined; size: ImageSize; alt?: string }>()

const loaded = ref(false)
const failed = ref(false)
const src = computed(() => imageUrl(props.path, props.size))

watch(src, () => {
  loaded.value = false
  failed.value = false
})
</script>

<template>
  <span class="img-box">
    <img
      v-if="src && !failed"
      :src="src"
      :alt="alt || ''"
      class="img-el"
      :class="{ 'img-loaded': loaded }"
      @load="loaded = true"
      @error="failed = true"
    />
  </span>
</template>
