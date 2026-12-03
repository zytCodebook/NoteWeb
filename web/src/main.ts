import { createApp } from 'vue'
import { createRouter, createWebHistory } from 'vue-router'
import App from './App.vue'
import WorkbenchView from './WorkbenchView.vue'
import WorkspaceView from './WorkspaceView.vue'
import ProjectsView from './ProjectsView.vue'
import ProjectView from './ProjectView.vue'
import SettingsView from './SettingsView.vue'
import './style.css'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', component: WorkbenchView },
    { path: '/knowledge/:workspaceId?', name: 'knowledge', component: WorkspaceView },
    { path: '/projects', name:'projects', component:ProjectsView },
    { path: '/projects/:projectId', name:'project', component:ProjectView },
    { path: '/projects/:projectId/settings', name:'project-settings', component:ProjectView },
    { path: '/projects/:projectId/rules', name:'project-rules', component:ProjectView },
    { path: '/settings', name:'settings', component:SettingsView },
  ],
})

createApp(App).use(router).mount('#app')
