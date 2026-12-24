<script setup lang="ts">
import { routeTo } from "./state";
defineProps<{ text: string }>();
</script>
<template>
  <div class="panel access-note">
    <span>{{ text }}</span
    ><button @click="routeTo(12)">Connection settings</button>
  </div>
</template>
