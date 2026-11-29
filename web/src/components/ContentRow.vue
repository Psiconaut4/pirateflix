<script setup lang="ts">
defineProps<{ title: string; rowId: string }>()
</script>

<template>
  <section class="row-block" data-scroll-block>
    <h2 class="row-title">{{ title }}</h2>
    <div class="row-scroll" data-scroll-x :data-nav-region="'row-' + rowId" data-nav-axis="h">
      <slot />
    </div>
  </section>
</template>
