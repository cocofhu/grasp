<template>
  <ul class="studio-cards m-0 grid list-none gap-3 p-0 sm:gap-4">
    <slot />
  </ul>
</template>

<style scoped>
.studio-cards {
  grid-template-columns: repeat(auto-fill, minmax(min(100%, clamp(300px, 30%, 460px)), 1fr));
}
</style>
