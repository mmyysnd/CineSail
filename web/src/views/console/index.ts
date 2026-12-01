// 管理后台的全部页面与样式。只由路由在第一次进入 /console 时加载，前台不引用这里的任何东西。
import '@/styles/console.css'

export { default as ConsoleShell } from './ConsoleShell.vue'
export { default as ConsoleLogin } from './ConsoleLogin.vue'
export { default as Overview } from './Overview.vue'
export { default as Libraries } from './Libraries.vue'
export { default as Users } from './Users.vue'
export { default as Playback } from './Playback.vue'
export { default as Plugins } from './Plugins.vue'
export { default as Activity } from './Activity.vue'
export { default as Settings } from './Settings.vue'
