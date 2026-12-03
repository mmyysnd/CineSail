# 阶段 11 验证的素材准备。由 verify-stage6.sh 在 CINESAIL_VERIFY_STAGE=11 时载入（source），不单独运行。
# 用到它的变量：here、data_dir、play_root、showcase_root、remote；产出 remote_dir、extra_movies、plugin_packages、order_package。
# 所有素材都写在 data/ 下的一个临时文件夹里，不碰仓库里的演示片库。

stage11_root="$(mktemp -d "$here/data/stage11-media-XXXXXX")"
mkdir -p "$stage11_root/movies" "$stage11_root/remote/posters" "$stage11_root/plugins"

# "远端地址"：在原有内容之外多放几张海报，扮演示例资料插件的图片服务器。
cp -r "$play_root/remote/." "$stage11_root/remote/"
remote_dir="$stage11_root/remote"
paint() { # 文件名 起始颜色 结束颜色 尺寸
  ffmpeg -hide_banner -loglevel error -y -f lavfi \
    -i "gradients=s=$4:c0=0x$2:c1=0x$3:x0=0:y0=0:x1=${4%x*}:y1=${4#*x}" \
    -frames:v 1 "$stage11_root/remote/posters/$1"
}
paint echo-north.jpg 14324f 9fd3e6 600x900
paint echo-north-wide.jpg 14324f 9fd3e6 1280x720
paint paper-boat.jpg c96a3b f3d9a4 600x900
paint paper-boat-wide.jpg c96a3b f3d9a4 1280x720
paint night-beacon.jpg 1a1433 e0b04a 600x900
paint night-beacon-wide.jpg 1a1433 e0b04a 1280x720

# 三部没有简介、没有海报的电影：片名与示例资料插件自带的资料表对得上。影片内容借用演示片库里的一段短片。
sample="$(find "$showcase_root/movies" -name '*.strm' | head -n 1)"
for title in "北纬的回声 (2023)" "纸船与海 (2021)" "夜航灯塔 (2024)"; do
  mkdir "$stage11_root/movies/$title"
  cp "$sample" "$stage11_root/movies/$title/$title.strm"
done
# 一部只有装了解析插件才放得出来的影片：.strm 里写的是 demo:// 开头的地址。
mkdir "$stage11_root/movies/信使 (2022)"
printf 'demo://letter.mp4\n' >"$stage11_root/movies/信使 (2022)/信使 (2022).strm"
extra_movies=",\"$stage11_root/movies\""

# 把三个示例插件打成插件包。
for name in metadata-sidecar resolver-demo player-skip; do
  go run ./tools/packplugin --out "$stage11_root/plugins/$name.csplugin" "plugins/examples/$name"
done
plugin_packages="$stage11_root/plugins"

# 第二个刮削插件，只用来试"每个分类单独选用刮削插件并排先后"：给上面三部电影各一段注明出处的简介，
# 别的资料一概不给，所以一眼看得出采用的是谁的简介。它是演示素材，不是给人照着改的示例，
# 就地生成，不放进 plugins/examples；也不和三个示例插件包放在一起，到"怎么试"的那一步再单独上传。
mkdir -p "$stage11_root/second-source" "$stage11_root/order"
cat >"$stage11_root/second-source/plugin.json" <<'JSON'
{
  "id": "demo.second-source",
  "name": { "zh-CN": "演示资料乙", "en": "Demo Source B" },
  "version": "1.0.0",
  "apiVersion": 1,
  "description": {
    "zh-CN": "演示素材：给三部演示影片各一段注明出处的简介，用来试刮削插件的先后顺序。不访问任何网站。",
    "en": "Demo material: gives three demo titles an overview that names its source, for trying out the order of metadata plugins. It contacts no site."
  },
  "author": "CineSail",
  "license": "MIT",
  "provides": ["metadata"],
  "main": "main.js"
}
JSON
cat >"$stage11_root/second-source/main.js" <<'JS'
// 演示素材：第二个资料来源。给三部演示影片各一段注明出处的简介，其余资料一概不给。
// 排在别的资料插件前面时，这段简介被采用；排在后面时用不上。
const OVERVIEWS = [
  {
    titles: ['北纬的回声', 'Echoes of the North'],
    zh: '【演示资料乙】她带着一支话筒回到北方，想赶在灯塔拆掉之前，把小城的声音都留下来。',
    en: '[Demo Source B] She comes home to the north with a microphone, hoping to keep the sounds of the town before the lighthouse comes down.',
  },
  {
    titles: ['纸船与海', 'Paper Boats'],
    zh: '【演示资料乙】一百只纸船，两个孩子，还有一个快要结束的夏天。',
    en: '[Demo Source B] A hundred paper boats, two children, and a summer that is almost over.',
  },
  {
    titles: ['夜航灯塔', 'Night Beacon'],
    zh: '【演示资料乙】风暴夜里，守塔人收到了一段没有署名的呼叫。',
    en: '[Demo Source B] On a stormy night the lighthouse keeper picks up a call that nobody signed.',
  },
]

function normalize(text) {
  return String(text || '')
    .toLowerCase()
    .replace(/[\s·:：,，.。!！?？'"“”‘’\-_]/g, '')
}

module.exports = {
  metadata: {
    lookup(req) {
      if (req.type !== 'movie') return null
      const wanted = [normalize(req.title), normalize(req.originalTitle)].filter(Boolean)
      const entry = OVERVIEWS.find((item) => item.titles.some((title) => wanted.includes(normalize(title))))
      if (!entry) return null
      return { overview: String(req.language).toLowerCase().indexOf('zh') === 0 ? entry.zh : entry.en }
    },
  },
}
JS
go run ./tools/packplugin --out "$stage11_root/order/second-source.csplugin" "$stage11_root/second-source"
order_package="$stage11_root/order/second-source.csplugin"
