// demodata is a development-only helper for the verification scripts.
//
// 播放功能做好之前没有地方产生观看记录，"我的 → 观看历史"只看得到空状态。
// 这个工具往一个验证用的数据目录里放几条演示用的个人数据：观看记录（今天、昨天、几天前、更早各有一些，
// 有看到一半的也有看完的）和几个收藏，用来查看"我的"两个页签有内容时的样子，以及逐条移除与清空。
// 加上 --add-user 时改做另一件事：建一个普通用户（验证"普通用户进不了管理后台"用；用户管理页做好之前没有别的办法建账户）。
// 它只写数据目录里的数据库，不碰媒体文件夹；不会被编进正式程序。
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/mmyysnd/CineSail/internal/auth"
	"github.com/mmyysnd/CineSail/internal/db"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// 每条记录：看的是哪一类条目、多久以前看的、看到了百分之几（100 表示看完）。
var plan = []struct {
	kind    string
	ago     time.Duration
	percent int
}{
	{"movie", 20 * time.Minute, 42},
	{"episode", 3 * time.Hour, 71},
	{"movie", 26 * time.Hour, 100},
	{"video", 28 * time.Hour, 18},
	{"episode", 3 * 24 * time.Hour, 100},
	{"movie", 3*24*time.Hour + 2*time.Hour, 63},
	{"movie", 5 * 24 * time.Hour, 9},
	{"episode", 12 * 24 * time.Hour, 100},
	{"movie", 40 * 24 * time.Hour, 88},
	{"movie", 400 * 24 * time.Hour, 100},
}

func run() error {
	dataDir := flag.String("data", "", "验证用的数据目录")
	username := flag.String("user", "admin", "给哪个账户放演示数据")
	addUser := flag.String("add-user", "", "只建一个普通用户（用户名），不放演示数据")
	password := flag.String("password", "", "与 --add-user 一起用：这个用户的密码")
	display := flag.String("display", "", "与 --add-user 一起用：显示名称（不写则与用户名相同）")
	flag.Parse()
	if *dataDir == "" {
		return errors.New("请指定数据目录：go run ./tools/demodata --data <数据目录>")
	}
	ctx := context.Background()
	database, err := db.Open(ctx, *dataDir)
	if err != nil {
		return err
	}
	defer database.Close()
	if *addUser != "" {
		return createUser(ctx, database, *addUser, *display, *password)
	}

	var userID int64
	if err = database.Read.QueryRowContext(ctx, "SELECT id FROM users WHERE username=?", *username).Scan(&userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("没有名为 %s 的账户", *username)
		}
		return err
	}

	// 每一类各取一批条目，新加入的在前；分集每部剧只取一集，免得历史里全是同一部剧。
	// 观看记录只用有时长的（电影、分集、普通视频）；剧集本身没有时长，只用来收藏。
	picked := map[string][]item{}
	for _, kind := range []string{"movie", "episode", "video", "series"} {
		// 最后一列只用来挑行：分集按"正片季在前、集数靠前"取每部剧的第一集，
		// SQLite 在带 min 的分组查询里，其余列取自最小的那一行。
		query := `SELECT i.id,coalesce(i.runtime_ms,0),0 FROM items i WHERE i.type=? AND i.missing_since IS NULL`
		switch kind {
		case "series":
		case "episode":
			query = `SELECT i.id,i.runtime_ms,min(CASE WHEN i.season_number>0 THEN i.season_number ELSE 999 END*1000+coalesce(i.episode_number,0))
				FROM items i WHERE i.type=? AND i.missing_since IS NULL AND coalesce(i.runtime_ms,0)>0 GROUP BY i.series_id`
		default:
			query += ` AND coalesce(i.runtime_ms,0)>0`
		}
		rows, err := database.Read.QueryContext(ctx, query+` ORDER BY i.added_at DESC,i.id LIMIT 12`, kind)
		if err != nil {
			return err
		}
		for rows.Next() {
			var it item
			var order int64
			if err = rows.Scan(&it.id, &it.runtime, &order); err != nil {
				_ = rows.Close()
				return err
			}
			picked[kind] = append(picked[kind], it)
		}
		if err = rows.Close(); err != nil {
			return err
		}
	}

	now := time.Now()
	tx, err := database.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck -- commit closes the transaction.
	// 收藏：几部电影、两部剧集、一个视频，收藏时间依次错开。取的是各类里排在后面的，尽量不与观看记录重复。
	favorites := 0
	for _, pick := range []struct {
		kind  string
		count int
	}{{"movie", 4}, {"series", 2}, {"video", 1}} {
		pool := picked[pick.kind]
		for i := 0; i < pick.count && i < len(pool); i++ {
			it := pool[len(pool)-1-i]
			favorites++
			if _, err = tx.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,favorite,favorited_at) VALUES(?,?,1,?)
				ON CONFLICT(user_id,item_id) DO UPDATE SET favorite=1,favorited_at=excluded.favorited_at`,
				userID, it.id, now.Add(-time.Duration(favorites)*time.Hour).Unix()); err != nil {
				return err
			}
		}
	}
	written := 0
	for _, entry := range plan {
		pool := picked[entry.kind]
		if len(pool) == 0 {
			continue
		}
		it := pool[0]
		picked[entry.kind] = pool[1:]
		played, position := 0, it.runtime*int64(entry.percent)/100
		if entry.percent >= 100 {
			// 看完的条目续播位置归零，与正式的播放记录一致。
			played, position = 1, 0
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO user_data(user_id,item_id,position_ms,duration_ms,played,play_count,last_played_at) VALUES(?,?,?,?,?,1,?)
			ON CONFLICT(user_id,item_id) DO UPDATE SET position_ms=excluded.position_ms,duration_ms=excluded.duration_ms,played=excluded.played,
			play_count=user_data.play_count+1,last_played_at=excluded.last_played_at`,
			userID, it.id, position, it.runtime, played, now.Add(-entry.ago).Unix()); err != nil {
			return err
		}
		written++
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("已为账户 %s 放入 %d 条演示用的观看记录和 %d 个收藏。\n", *username, written, favorites)
	return nil
}

// createUser 建一个普通用户，权限与新注册的用户相同。
func createUser(ctx context.Context, database *db.DB, username, display, password string) error {
	if fields := auth.ValidateCredentials(username, password); len(fields) > 0 {
		return fmt.Errorf("用户名或密码不符合要求：%v", fields)
	}
	if display == "" {
		display = username
	}
	hash, err := auth.HashPassword(ctx, password)
	if err != nil {
		return err
	}
	policy, err := json.Marshal(auth.DefaultPolicy())
	if err != nil {
		return err
	}
	if _, err = database.Write.ExecContext(ctx, "INSERT INTO users(username,display_name,password_hash,role,policy,created_at) VALUES(?,?,?,'user',?,?)",
		username, display, hash, string(policy), time.Now().Unix()); err != nil {
		return err
	}
	fmt.Println("已建立普通用户 " + username + "。")
	return nil
}

type item struct {
	id      int64
	runtime int64
}
