#!/usr/bin/env bash
set -euo pipefail
[[ -f /.dockerenv && -f /run/cinesail-stage12-test && ! -e /etc/cinesail ]] || { echo 'Run only via scripts/verify-install.sh in a new test container' >&2; exit 1; }
cd /root
version=0.0.0-test; archive=cinesail-$version-linux-amd64.tar.gz; data='/srv/CineSail test'
mkdir good bad; tar -czf "good/$archive" cinesail cinesail.service; (cd good; sha256sum "$archive" > SHA256SUMS)
args=(--version "$version" --package-dir /root/good)
reject() { if "$@"; then echo "Unexpected success: $*" >&2; exit 1; fi; }
bash install.sh "${args[@]}" --port 7352 --data "$data"
[[ $(systemctl show cinesail -p User --value) == cinesail ]]; systemctl is-enabled --quiet cinesail
/usr/local/bin/cinesail health --port 7352
mkdir /srv/media
/usr/lib/jellyfin-ffmpeg/ffmpeg -hide_banner -loglevel error -f lavfi -i testsrc2=s=320x180:d=3 -f lavfi -i sine=d=3 -c:v libx264 -c:a aac -movflags +faststart '/srv/media/Sails (2026).mp4'
password=$(cat /proc/sys/kernel/random/uuid); url=http://127.0.0.1:7352
api() { curl -fsS -b /root/cookies -c /root/cookies -H 'X-Requested-With: CineSail' -H 'Content-Type: application/json' "$@"; }
api --data-binary "{\"language\":\"en\",\"theme\":\"auto\",\"guest\":false,\"admin\":{\"username\":\"captain\",\"password\":\"$password\"},\"library\":{\"name\":\"Films\",\"kind\":\"movie\",\"folders\":[\"/srv/media\"]}}" "$url/api/setup" >/dev/null
for _ in {1..30}; do
  item=$(api "$url/api/libraries/1/items" | python3 -c 'import sys,json; print(next((x["id"] for x in json.load(sys.stdin)["items"] if x["title"] == "Sails"),""))')
  if [[ $item ]]; then break; fi; sleep 1
done
[[ $item ]]
stream=$(api --data-binary "{\"itemId\":$item,\"caps\":{\"containers\":[\"mp4\"],\"video\":[{\"codec\":\"h264\",\"maxBitDepth\":8}],\"audio\":[\"aac\"],\"maxWidth\":1920,\"maxHeight\":1080}}" "$url/api/playback/start" | python3 -c 'import sys,json; result=json.load(sys.stdin); assert result["mode"]=="direct"; print(result["stream"]["url"])')
api "$url$stream" -o /root/played.mp4; cmp /root/played.mp4 '/srv/media/Sails (2026).mp4'
printf '\nCINESAIL_LOG_LEVEL=warn\n' >> /etc/cinesail/cinesail.env; cp /etc/cinesail/cinesail.env /root/saved.env
bash install.sh --update "${args[@]}"; bash install.sh "${args[@]}" --no-ffmpeg
cmp /etc/cinesail/cinesail.env /root/saved.env
login() { api --data-binary "{\"username\":\"captain\",\"password\":\"$password\"}" "$url/api/auth/login" >/dev/null; }
login
hold_lock() {
  rm -f /run/cinesail-lock-ready /run/cinesail-lock-release
  flock -n "$1" bash -c 'touch /run/cinesail-lock-ready; while [[ ! -f /run/cinesail-lock-release ]]; do sleep 0.1; done' &
  holder=$!
  for _ in {1..100}; do [[ ! -f /run/cinesail-lock-ready ]] || break; sleep 0.1; done
  [[ -f /run/cinesail-lock-ready ]]
}
release_lock() { touch /run/cinesail-lock-release; wait "$holder"; }
for lock in cinesail.maintenance.lock cinesail.lock; do
  if [[ $lock == cinesail.lock ]]; then systemctl stop cinesail; fi
  hold_lock "$data/$lock"
  reject bash install.sh --update "${args[@]}" --no-ffmpeg
  reject bash install.sh --uninstall --purge
  [[ -s $data/cinesail.db && -s /etc/systemd/system/cinesail.service && -s /etc/cinesail/cinesail.env ]]
  if [[ $lock == cinesail.lock ]]; then [[ $(systemctl is-active cinesail || :) == inactive ]]; else systemctl is-active --quiet cinesail; fi
  release_lock; systemctl start cinesail; /usr/local/bin/cinesail health --port 7352 >/dev/null || { sleep 1; /usr/local/bin/cinesail health --port 7352; }
  login
done
pid=$(systemctl show cinesail -p MainPID --value); cp good/* bad/; printf '\n' >> "bad/$archive"
reject bash install.sh --update --package-dir /root/bad --version "$version"
[[ $(systemctl show cinesail -p MainPID --value) == "$pid" ]]
install -d -m 0755 /run/cinesail-install-fixture
cat > /run/cinesail-install-fixture/bad-migration.py <<'PY'
import os, sqlite3
with sqlite3.connect(os.path.join(os.environ['CINESAIL_DATA'], 'cinesail.db')) as db:
    db.execute('CREATE TABLE incomplete_migration(id INTEGER)')
raise SystemExit(1)
PY
mkdir bad/input; cp cinesail bad/input/
sed '/^ExecStart=/i ExecStartPre=/usr/bin/python3 /run/cinesail-install-fixture/bad-migration.py' cinesail.service > bad/input/cinesail.service
tar -czf "bad/$archive" -C bad/input cinesail cinesail.service; (cd bad; sha256sum "$archive" > SHA256SUMS)
reject bash install.sh --update --package-dir /root/bad --version "$version" --no-ffmpeg
systemctl is-active --quiet cinesail; cmp /etc/systemd/system/cinesail.service cinesail.service; cmp /etc/cinesail/cinesail.env /root/saved.env
python3 - "$data/cinesail.db" <<'PY'
import sys, sqlite3
with sqlite3.connect(f'file:{sys.argv[1]}?mode=ro', uri=True) as db:
    assert not db.execute("SELECT name FROM sqlite_master WHERE name='incomplete_migration'").fetchall()
PY
login
bash install.sh --uninstall; bash install.sh --uninstall
[[ -s $data/cinesail.db && -s /etc/cinesail/cinesail.env && ! -e /etc/systemd/system/cinesail.service && ! -e /opt/cinesail/cinesail && ! -L /usr/local/bin/cinesail ]]
bash install.sh "${args[@]}" --no-ffmpeg; login
mkdir "$data/mounted"; mount -t tmpfs none "$data/mounted"
reject bash install.sh --uninstall --purge; umount "$data/mounted"
bash install.sh --uninstall --purge; bash install.sh --uninstall --purge
[[ ! -e $data && ! -e /etc/cinesail/cinesail.env && -s '/srv/media/Sails (2026).mp4' ]]
