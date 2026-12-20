import { createApp } from 'vue'
import './style.css'
import App from './App.vue'
import { installDemo, isDemo } from './demo'

if (isDemo()) installDemo()

createApp(App).mount('#app')
