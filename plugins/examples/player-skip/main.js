// 示例：播放器插件的服务端部分。
//
// 播放器插件的主体在 web/index.js（运行在观看者的浏览器里）。这里只演示 rpc：
// 浏览器端用 ctx.rpc('skipped', …) 调用下面的方法，把"按了几次快进"记在服务端。
//
// 注意：任何能浏览网站的人（开启访客观看时包括访客）都调得到 rpc。
// 不要在这里返回机密配置，也不要无条件相信 params。

module.exports = {
  rpc: {
    // 记一次快进，返回全站一共按了多少次。
    skipped(params, caller) {
      const seconds = Number(params && params.seconds)
      if (!Number.isFinite(seconds) || seconds <= 0 || seconds > 600) {
        throw new Error('seconds must be a number between 1 and 600')
      }
      const total = (cs.storage.get('total') || 0) + 1
      cs.storage.set('total', total)
      // 访客没有 userId；只给登录用户各记各的。
      if (caller.userId !== null) {
        const key = 'user:' + caller.userId
        cs.storage.set(key, (cs.storage.get(key) || 0) + 1)
      }
      return { total }
    },

    total() {
      return { total: cs.storage.get('total') || 0 }
    },
  },
}
