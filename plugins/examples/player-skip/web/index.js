// 示例：播放器插件的浏览器端入口。
//
// 这是一个标准的 ES 模块，导出 activate。它在观看者第一次打开播放器时加载一次；
// 之后每开始播放一个视频，ctx.player.onCreate 登记的函数被调用一次。
// 演示的要点：
//   · ctx.config：清单里标记了 "public" 的配置项（这里是快进时长）
//   · ctx.t：插件自己的多语言文案（locales/*.json）
//   · ctx.storage：保存在观看者浏览器里的小设置
//   · ctx.rpc：调用本插件 main.js 里的服务端方法
//   · player.addControl / addSetting / notice / on

const ICON =
  '<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" ' +
  'stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
  '<path d="M5 5.5v13l8-6.5z"/><path d="M13 5.5v13l8-6.5z"/></svg>'

export function activate(ctx) {
  const seconds = Number(ctx.config.seconds) || 85

  ctx.player.onCreate((player) => {
    // 直播没有可以跳过的片头。
    if (player.info.live) return

    let announce = ctx.storage.get('announce') !== false

    player.addControl({
      name: 'skip',
      position: 'right',
      label: ctx.t('skip', { n: seconds }),
      icon: ICON,
      onClick() {
        const duration = player.duration
        const target = player.currentTime + seconds
        // 快到结尾了就不跳了，免得直接跳到下一集。
        if (duration > 0 && target >= duration - 5) {
          player.notice(ctx.t('nearEnd'))
          return
        }
        player.currentTime = target
        if (announce) player.notice(ctx.t('skipped', { n: seconds }))
        // 记一次；记不上不影响快进本身。
        ctx.rpc('skipped', { seconds, itemId: player.info.itemId }).catch(() => undefined)
      },
    })

    player.addSetting({
      name: 'announce',
      label: ctx.t('announce'),
      type: 'switch',
      value: announce,
      onChange(value) {
        announce = value === true
        ctx.storage.set('announce', announce)
      },
    })

    // 返回的函数在这个视频结束播放时执行。按钮和设置项由网站自动移除，这里不用管。
    return () => undefined
  })
}
