<script setup lang="ts">
import { theme } from './appearance'
</script>

<template>
  <main class="shell">
    <header class="app-header">
      <RouterLink to="/" class="wordmark">DevKnowledge</RouterLink>
      <nav class="app-nav" aria-label="主导航">
        <RouterLink to="/">工作台</RouterLink>
        <RouterLink to="/knowledge">工作区</RouterLink>
        <RouterLink to="/projects">Projects</RouterLink>
        <RouterLink to="/settings">Settings</RouterLink>
        <label class="appearance">Appearance <select v-model="theme" aria-label="Appearance"><option value="light">Light</option><option value="dark">Dark</option><option value="system">System</option></select></label>
      </nav>
    </header>
    <RouterView />
  </main>
</template>
