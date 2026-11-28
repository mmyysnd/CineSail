# 阶段 11 验证的素材准备。由 verify-stage6.sh 在 CINESAIL_VERIFY_STAGE=11 时载入（source），不单独运行。
# 用到它的变量：here、data_dir、play_root、showcase_root、remote；产出 remote_dir、extra_movies、plugin_packages。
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
