<template>
  <el-container class="layout-container">
    <el-header class="header">
      <div class="header-left">
        <span class="brand">{{ $t('layout.title') }}</span>
        <nav class="nav-links">
          <button
            class="nav-link"
            :class="{ active: activeMenu === 'Dashboard' }"
            @click="handleNav('Dashboard')"
          >{{ $t('layout.navProxies') }}</button>
          <button
            class="nav-link"
            :class="{ active: activeMenu === 'CloudBase' }"
            @click="handleNav('CloudBase')"
          >{{ $t('layout.navCloudBase') }}</button>
        </nav>
      </div>
      <div class="header-right">
        <LangSwitcher />
        <el-button type="danger" @click="handleLogout" style="margin-left: 20px;">{{ $t('layout.logout') }}</el-button>
      </div>
    </el-header>
    <el-main>
      <router-view />
    </el-main>
  </el-container>
</template>

<script setup>
import { computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import LangSwitcher from '../components/LangSwitcher.vue'

const router = useRouter()
const route = useRoute()

const activeMenu = computed(() => (route.name === 'CloudBase' ? 'CloudBase' : 'Dashboard'))

const handleNav = (name) => {
  if (name !== route.name) router.push({ name })
}

const handleLogout = () => {
  localStorage.removeItem('authToken')
  router.push({ name: 'Login' })
}
</script>

<style scoped>
.layout-container {
  height: 100vh;
}
.header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
.header-right {
  display: flex;
  align-items: center;
}
.header-left {
  display: flex;
  align-items: center;
  gap: 24px;
  min-width: 0;
  flex: 1;
}
.brand {
  white-space: nowrap;
}
.nav-links {
  display: flex;
  gap: 4px;
}
.nav-link {
  background: transparent;
  border: none;
  border-bottom: 2px solid transparent;
  color: #cfd3dc;
  font-size: 14px;
  height: 60px;
  padding: 0 14px;
  cursor: pointer;
  white-space: nowrap;
}
.nav-link:hover {
  color: #fff;
}
.nav-link.active {
  color: #fff;
  border-bottom-color: #fff;
}
.header {
  background-color: #303133;
  color: #fff;
  font-size: 20px;
}
.header-right .el-button.el-button--danger:hover,
.header-right .el-button.el-button--danger:focus {
    background-color: var(--el-color-danger);
    border-color: var(--el-color-danger);
}
</style>