package main

// 演示片库的内容清单：片名、简介、人物全部是为演示虚构的，与任何真实作品无关。
// 改动这里以后重新运行生成命令，旧的演示片库会被整个重建。

type showPerson struct {
	name     string
	hue      float64
	portrait bool // 是否生成头像；没有头像的人在界面上显示姓名首字
}

var showPeople = []showPerson{
	{"闻筝", 18, true}, {"岑牧", 205, true}, {"苏既白", 330, false}, {"骆一苇", 150, true},
	{"姜拾月", 285, true}, {"祁朗", 30, false}, {"贺兰舟", 190, true}, {"温以宁", 350, true},
	{"池砚", 95, false}, {"褚青禾", 255, true}, {"阮星回", 60, false}, {"应知远", 220, true},
	{"玛拉·奥森", 12, true}, {"丹尼尔·费舍", 170, false}, {"尤娜·帕克", 310, true}, {"莱昂·卡斯特", 240, false},
}

type showRole struct{ name, role string }

type showVersion struct {
	label  string // 文件名里的版本标注；只有一个版本时留空
	sample string // 样片规格，见 showcase.go 的说明；以 http 开头时写成远端地址
}

type showMovie struct {
	title, original string
	year            int
	rating          float64 // 0 表示没有评分
	genres          []string
	scene           string // 画面类型；留空表示没有任何图片
	hue             float64
	noBackdrop      bool
	versions        []showVersion
	tagline, plot   string
	cast            []showRole
	director        string
	studio, mpaa    string
	runtime         int  // 只有远端片源才需要：写进 NFO 的片长（分钟）
	days            int  // 多少天前加入片库
	subtitles       bool // 旁边放外挂字幕
}

var showMovies = []showMovie{
	{title: "潮汐信号", original: "Tidal Signal", year: 2025, rating: 8.7, genres: []string{"科幻", "悬疑"}, scene: "sea", hue: 18, days: 1, subtitles: true,
		versions: []showVersion{{"4K HDR", "2160hdr:128:dual"}, {"1080p", "1080:128:51"}},
		tagline:  "海退去的那一夜，有人在水下回了话。",
		plot:     "一座海洋观测站连续三十天收到来自海沟深处的规律脉冲。声学工程师沈听澜被派去关掉这台“出了故障”的设备，却发现信号每一次都在回答她前一天说过的话。",
		cast:     []showRole{{"闻筝", "沈听澜"}, {"岑牧", "站长老贺"}, {"玛拉·奥森", "伊娃"}, {"池砚", "小满"}, {"丹尼尔·费舍", "调查员"}, {"褚青禾", "母亲"}},
		director: "柏舟", studio: "栖云影业", mpaa: "PG-13"},
	{title: "零度以北", original: "North of Zero", year: 2024, rating: 8.2, genres: []string{"冒险", "剧情"}, scene: "snow", hue: 0, days: 2,
		versions: []showVersion{{"", "2160:137:51"}},
		tagline:  "补给船没有来，他决定自己走出去。",
		plot:     "气象员许朝在极地小站守了六个冬天。最后一班补给船迟迟不到，他带上雪橇犬徒步两百公里，去找那座早已从地图上划掉的灯标。",
		cast:     []showRole{{"祁朗", "许朝"}, {"尤娜·帕克", "无线电里的声音"}, {"应知远", "老站长"}},
		director: "叶渡", studio: "北岸映画"},
	{title: "第七个站台", original: "Platform Seven", year: 2025, rating: 8.4, genres: []string{"悬疑", "惊悚"}, scene: "beams", hue: 200, days: 3,
		versions: []showVersion{{"", "2160hdr:112:51"}},
		plot:     "末班地铁本该只停六站。实习调度员在监控里看见列车驶进了一个图纸上不存在的站台，而站台上的人正抬头看着摄像头。",
		cast:     []showRole{{"骆一苇", "方野"}, {"应知远", "值班长"}, {"丹尼尔·费舍", "工程师"}, {"阮星回", "乘客"}},
		director: "柏舟", studio: "栖云影业", mpaa: "PG-13"},
	{title: "纸月亮旅馆", original: "Paper Moon Inn", year: 2023, rating: 7.9, genres: []string{"爱情", "喜剧"}, scene: "city", hue: 22, days: 4,
		versions: []showVersion{{"", "1080:108:st"}},
		plot:     "一家只在夜里营业的小旅馆，房客必须在天亮前讲完一个真实的故事才能退房。夜班前台阿梨听了三年别人的故事，这天晚上轮到她自己。",
		cast:     []showRole{{"姜拾月", "阿梨"}, {"贺兰舟", "周迟"}, {"褚青禾", "老板娘"}},
		director: "莫问溪", studio: "北岸映画"},
	{title: "深蓝备忘录", original: "Deep Blue Memo", year: 2025, rating: 8.1, genres: []string{"科幻", "惊悚"}, scene: "orbit", hue: 0, days: 5,
		versions: []showVersion{{"4K", "2160:137:51"}, {"1080p", "1080:137:st"}, {"720p", "720:137:st"}},
		tagline:  "别相信第一张便条。",
		plot:     "失忆的潜航员在减压舱里醒来，舱壁上贴满了她自己笔迹的便条。最后一张写着：别相信第一张。",
		cast:     []showRole{{"闻筝", "潜航员"}, {"丹尼尔·费舍", "通讯员"}, {"祁朗", "医生"}},
		director: "柏舟", studio: "栖云影业", mpaa: "PG-13"},
	{title: "长夜电台", original: "Night Frequency", year: 2024, rating: 7.8, genres: []string{"剧情", "音乐"}, scene: "bokeh", hue: 30, days: 6,
		versions: []showVersion{{"", "1080:101:st"}},
		plot:     "凌晨两点的音乐节目只剩最后一期。主持人打开热线，决定把整晚的时间交给打进电话的陌生人。",
		cast:     []showRole{{"苏既白", "南乔"}, {"阮星回", "导播"}, {"莱昂·卡斯特", "听众"}},
		director: "莫问溪"},
	{title: "萤火集市", original: "Firefly Market", year: 2025, rating: 8.3, genres: []string{"奇幻", "冒险"}, scene: "forest", hue: 0, days: 7,
		versions: []showVersion{{"", "2160hdr:112:51"}},
		plot:     "每年夏至，河滩上会出现一座只开一夜的集市。摊主收的不是钱，是一段你愿意忘掉的记忆。",
		cast:     []showRole{{"池砚", "阿禾"}, {"姜拾月", "摊主"}, {"岑牧", "摆渡人"}},
		director: "康斯坦丝·雷", studio: "栖云影业"},
	{title: "逆风起跑", original: "Headwind", year: 2024, rating: 7.4, genres: []string{"运动", "剧情"}, scene: "fields", hue: 0, days: 8,
		versions: []showVersion{{"", "1080:108:st"}},
		plot:     "三十四岁的短跑选手在退役发布会前夜撕掉了讲稿。她还想再跑一次，哪怕只是为了输得明白。",
		cast:     []showRole{{"骆一苇", "程一鸣"}, {"褚青禾", "教练"}},
		director: "康斯坦丝·雷"},
	{title: "盐与风", original: "Salt and Wind", year: 2022, rating: 8.0, genres: []string{"剧情", "家庭"}, scene: "dunes", hue: 8, days: 9,
		versions: []showVersion{{"", "1080:116:51"}},
		plot:     "晒盐人的女儿在父亲病倒后回到盐田。要保住这片滩涂，她得先学会父亲从不肯教她的那件事：看天。",
		cast:     []showRole{{"温以宁", "海青"}, {"岑牧", "父亲"}, {"贺兰舟", "收盐人"}},
		director: "叶渡", studio: "北岸映画"},
	{title: "零点以后", original: "After Zero Hour", year: 2024, rating: 6.9, genres: []string{"惊悚", "犯罪"}, scene: "city", hue: 200, noBackdrop: true, days: 10, runtime: 97,
		versions: []showVersion{{"", "https://example.invalid/showcase/after-zero-hour.mp4"}},
		plot:     "便利店的夜班店员发现，每天零点整进来的那位客人，买的东西总比前一天少一样。",
		cast:     []showRole{{"贺兰舟", "店员"}},
		director: "叶渡"},
	{title: "借来的星期天", original: "Borrowed Sunday", year: 2023, rating: 7.6, genres: []string{"喜剧", "爱情"}, scene: "rings", hue: 20, days: 12,
		versions: []showVersion{{"", "1080:101:st"}},
		plot:     "为了应付家里的催促，两个互相看不顺眼的同事约好假扮一个星期天的情侣。结果那个星期天，谁也没能按时结束。",
		cast:     []showRole{{"贺兰舟", "陈序"}, {"温以宁", "许愿"}},
		director: "莫问溪"},
	{title: "玻璃花园", original: "The Glass Garden", year: 2023, genres: []string{"科幻"}, days: 14,
		versions: []showVersion{{"", "1080:94:st"}},
		plot:     "植物学家在一座废弃温室里发现了一种只在有人注视时才开花的植物。",
		cast:     []showRole{{"苏既白", "植物学家"}},
		director: "康斯坦丝·雷"},
	{title: "环形铁路", original: "Loop Line", year: 2023, rating: 7.2, genres: []string{"犯罪", "惊悚"}, scene: "city", hue: 300, days: 15,
		versions: []showVersion{{"", "1080:101:st"}},
		plot:     "一列不会抵达终点的环线列车，一个必须在下一圈之前找到的人。",
		cast:     []showRole{{"祁朗", "乘警"}, {"阮星回", "记者"}},
		director: "叶渡"},
	{title: "两个人的环岛", original: "Round the Island", year: 2022, rating: 8.0, genres: []string{"冒险", "喜剧"}, scene: "fields", hue: 300, days: 18,
		versions: []showVersion{{"", "1080:116:51"}},
		plot:     "一对二十年没说过话的兄弟，为了完成父亲的遗愿，骑着同一辆三轮摩托绕岛一周。",
		cast:     []showRole{{"岑牧", "哥哥"}, {"应知远", "弟弟"}},
		director: "莫问溪", studio: "北岸映画"},
	{title: "第十三封回信", original: "The Thirteenth Reply", year: 2022, rating: 7.9, genres: []string{"悬疑", "剧情"}, scene: "aurora", hue: 0, days: 20,
		versions: []showVersion{{"", "1080:116:51"}},
		plot:     "档案管理员在一批退回的信件里发现，有人十二年来一直在替一位去世的收信人回信。第十三封，寄给了她。",
		cast:     []showRole{{"温以宁", "档案管理员"}, {"应知远", "邮差"}},
		director: "柏舟"},
	{title: "候鸟不南飞", original: "Birds That Stay", year: 2021, rating: 7.3, genres: []string{"剧情", "爱情"}, scene: "sea", hue: 325, days: 25,
		versions: []showVersion{{"", "1080:94:st"}},
		plot:     "湿地保护站来了一位只待一个冬天的志愿者。站长说，留下来过冬的鸟，都是有原因的。",
		cast:     []showRole{{"姜拾月", "志愿者"}, {"岑牧", "站长"}},
		director: "叶渡"},
	{title: "云端邮差", original: "The Cloud Courier", year: 2021, rating: 7.5, genres: []string{"奇幻", "家庭"}, scene: "rings", hue: 190, days: 30,
		versions: []showVersion{{"", "1080:94:st"}},
		plot:     "在一座建在云上的小镇，信件要靠风筝送达。十二岁的邮差学徒弄丢了一封写给“地面”的信，只好亲自下去找。",
		cast:     []showRole{{"池砚", "阿禾"}, {"姜拾月", "风筝匠"}},
		director: "康斯坦丝·雷", studio: "栖云影业", mpaa: "G"},
	{title: "山那边的灯", original: "Lights Beyond the Ridge", year: 2020, rating: 8.5, genres: []string{"剧情", "家庭"}, scene: "ridges", hue: 20, days: 45,
		versions: []showVersion{{"", "1080:123:51"}},
		plot:     "山村小学只剩下一个学生和一位快要退休的老师。电站检修的那个冬天，他们决定用一整个学期，给对面山头的人家做一盏看得见的灯。",
		cast:     []showRole{{"应知远", "老师"}, {"池砚", "石头"}, {"褚青禾", "石头的奶奶"}},
		director: "叶渡", studio: "北岸映画"},
	{title: "琥珀色的午后", original: "Amber Afternoon", year: 2019, rating: 7.7, genres: []string{"爱情", "剧情"}, scene: "forest", hue: 250, days: 60,
		versions: []showVersion{{"", "1080:94:st"}},
		plot:     "修表匠每天下午三点会给同一位客人留一把椅子。客人从不修表，只是来问：现在几点了。",
		cast:     []showRole{{"苏既白", "修表匠"}, {"姜拾月", "客人"}},
		director: "莫问溪"},
	{title: "最后的放映员", original: "The Last Projectionist", year: 2018, rating: 8.8, genres: []string{"剧情", "历史"}, scene: "beams", hue: 20, days: 90,
		versions: []showVersion{{"", "1080:131:51"}},
		tagline:  "只要还有一个人坐在台下，灯就不能亮。",
		plot:     "县城影院拆除前的最后一个月，老放映员坚持每晚放一部胶片电影，哪怕台下一个观众也没有。直到有一天，座位上多了一个孩子。",
		cast:     []showRole{{"应知远", "老秦"}, {"池砚", "豆子"}, {"褚青禾", "售票员"}, {"岑牧", "拆迁办主任"}},
		director: "叶渡", studio: "北岸映画"},
	{title: "码头少年", original: "Dockside Boys", year: 2017, rating: 7.0, genres: []string{"剧情", "犯罪"}, scene: "sea", hue: 200, noBackdrop: true, days: 120,
		versions: []showVersion{{"", "720:94:st"}},
		plot:     "三个在码头长大的少年捡到一只没人认领的集装箱。",
		cast:     []showRole{{"祁朗", "阿海"}, {"骆一苇", "小五"}},
		director: "柏舟"},
	{title: "静电", year: 2025, days: 11, versions: []showVersion{{"", "720:94:st"}}},
}

var showDocs = []showMovie{
	{title: "冰川之下", original: "Under the Glacier", year: 2024, rating: 9.1, genres: []string{"纪录", "自然"}, scene: "snow", hue: 350, days: 2,
		versions: []showVersion{{"", "2160hdr:86:71"}},
		tagline:  "一滴水，要走四千米。",
		plot:     "摄制组用三年时间跟随一条冰川的融水，从四千米的冰舌一路拍到入海口。镜头里没有旁白，只有水声。",
		director: "康斯坦丝·雷", studio: "北岸映画"},
	{title: "一座城的清晨", original: "A City at Dawn", year: 2025, rating: 8.3, genres: []string{"纪录", "人文"}, scene: "city", hue: 30, days: 6,
		versions: []showVersion{{"", "1080:52:st"}},
		plot:     "凌晨四点到七点，十二个人的三个小时：扫街的、卖早点的、赶头班车的，还有刚下夜班的。",
		director: "莫问溪"},
	{title: "候潮", original: "Waiting for the Tide", year: 2023, rating: 8.6, genres: []string{"纪录", "自然"}, scene: "sea", hue: 0, days: 11,
		versions: []showVersion{{"", "2160:64:st"}},
		plot:     "一年二十四次大潮，赶海人、候鸟和滩涂上的小生物各自的作息表。",
		director: "叶渡"},
	{title: "匠人手记", original: "Notes of a Craftsman", year: 2022, rating: 8.8, genres: []string{"纪录", "人文"}, scene: "rings", hue: 8, days: 40,
		versions: []showVersion{{"", "1080:94:st"}},
		plot:     "六位手艺人各自讲一件做坏了的作品，以及他们为什么把它留到今天。",
		director: "莫问溪", studio: "北岸映画"},
	{title: "追云的人", original: "Cloud Chasers", year: 2021, rating: 8.4, genres: []string{"纪录", "冒险"}, scene: "ridges", hue: 335, days: 70,
		versions: []showVersion{{"", "1080:101:st"}},
		plot:     "一群业余气象爱好者开着一辆旧面包车，追了整整一个雨季的积雨云。",
		director: "叶渡"},
	{title: "沙漠里的图书馆", original: "The Library in the Desert", year: 2020, rating: 8.9, genres: []string{"纪录", "历史"}, scene: "dunes", hue: 0, days: 100,
		versions: []showVersion{{"", "1080:108:st"}},
		plot:     "绿洲小城的一座私人藏书楼，四代人接力抄写、修补、晾晒同一批手稿。",
		director: "康斯坦丝·雷"},
}

type showSeason struct {
	number   int
	episodes []string // 每集标题
	plots    []string // 与标题一一对应，可以比标题少
	poster   bool     // 这一季是否有自己的海报
}

type showSeries struct {
	title, original string
	year            int
	rating          float64
	genres          []string
	scene           string
	hue             float64
	sample          string // 各集共用的样片规格
	thumbs          bool   // 是否给每集生成缩略图；否则留给网站自动截图
	status          string
	plot            string
	cast            []showRole
	studio          string
	days            int
	seasons         []showSeason
}

var showSeriesList = []showSeries{
	{title: "白塔镇", original: "Whitetower", year: 2023, rating: 8.6, genres: []string{"悬疑", "剧情"}, scene: "aurora", hue: 0, sample: "1080:48:51", thumbs: true, status: "Continuing", days: 1, studio: "北岸映画",
		plot: "海边小镇的白色灯塔在同一个夜晚熄灭又亮起。镇上的人醒来以后，都少了同一天的记忆。新来的档案员决定把那一天找回来。",
		cast: []showRole{{"闻筝", "林岛"}, {"岑牧", "镇长"}, {"尤娜·帕克", "灯塔看守"}, {"应知远", "老邮差"}, {"姜拾月", "诊所医生"}},
		seasons: []showSeason{
			{number: 1, poster: true, episodes: []string{"熄灯之夜", "少掉的一天", "潮位记录", "第二把钥匙", "邮局的地下室", "没有影子的人", "白塔之上", "天亮以前"},
				plots: []string{
					"档案员林岛到任的第一晚，灯塔熄了十一分钟。",
					"镇上所有的日历都从十七号直接翻到了十九号。",
					"一本潮位记录册里，夹着一页不属于任何年份的数据。",
					"灯塔的门有两把钥匙，其中一把从来没有人见过。",
					"邮局地下室里堆着三十年来没有寄出的信。",
					"诊所医生发现，有一位病人的病历是空白的。",
					"林岛第一次登上塔顶，看见了镇子的另一种样子。",
					"天亮之前，她必须决定要不要把那一天还给大家。",
				}},
			{number: 2, poster: true, episodes: []string{"回声", "旧船厂", "另一份名单", "涨潮线", "借来的名字", "盐雾", "灯语", "第十二夜"},
				plots: []string{"半年以后，镇上开始有人听见自己说过的话。", "废弃的船厂里停着一艘没有登记的船。"}},
			{number: 3, episodes: []string{"返航", "雾钟", "她记得的事", "断电", "最后一班渡轮", "白塔镇"}},
			{number: 0, episodes: []string{"幕后：搭一座塔", "主创访谈"}},
		}},
	{title: "轨道日志", original: "Orbital Log", year: 2025, rating: 8.3, genres: []string{"科幻", "冒险"}, scene: "orbit", hue: 150, sample: "2160hdr:58:51", thumbs: true, status: "Continuing", days: 3, studio: "栖云影业",
		plot: "近地轨道维修站只有四名船员。每一集是其中一个人的一份值班日志，直到这些日志开始互相矛盾。",
		cast: []showRole{{"骆一苇", "指令长"}, {"丹尼尔·费舍", "工程师"}, {"玛拉·奥森", "医生"}, {"祁朗", "飞行员"}},
		seasons: []showSeason{
			{number: 1, poster: true, episodes: []string{"第 1 日 交接", "第 9 日 微陨石", "第 23 日 静默", "第 40 日 舱外", "第 58 日 补给", "第 71 日 缺页"},
				plots: []string{"新一班船员抵达，上一班留下的日志少了最后三页。", "一粒沙子大小的陨石击穿了二号舱的隔热层。", "地面站连续九个小时没有回应。"}},
			{number: 2, episodes: []string{"归零", "第五个人", "备用氧气", "地面来电", "窗外", "最后一份日志"}},
		}},
	{title: "小满", original: "Grain Buds", year: 2024, rating: 8.9, genres: []string{"剧情", "家庭"}, scene: "fields", hue: 0, sample: "1080:52:st", thumbs: true, status: "Ended", days: 5, studio: "北岸映画",
		plot: "从城里辞职回乡的女儿，和守着十亩地不肯走的母亲，用一个节气的时间重新认识彼此。",
		cast: []showRole{{"温以宁", "小满"}, {"褚青禾", "母亲"}, {"贺兰舟", "农技员"}},
		seasons: []showSeason{{number: 1, episodes: []string{"立夏", "回来的人", "十亩地", "借雨", "麦子黄了", "赶集", "夜里的拖拉机", "小满"},
			plots: []string{"小满拖着两只箱子在村口下了车，母亲正在地里。", "村里人都想知道，她到底是回来看看，还是不走了。"}}}},
	{title: "十二楼的邻居", original: "Neighbors on Twelve", year: 2024, rating: 7.8, genres: []string{"喜剧", "生活"}, scene: "city", hue: 330, sample: "720:24:st", status: "Continuing", days: 9,
		plot:    "一栋老公寓的十二楼住着六户人家，共用一部总是坏掉的电梯。",
		cast:    []showRole{{"姜拾月", "1201"}, {"阮星回", "1203"}, {"莱昂·卡斯特", "1205"}, {"苏既白", "物业"}},
		seasons: []showSeason{{number: 1, episodes: []string{"电梯又坏了", "楼道里的冰箱", "谁动了我的快递", "天台菜园", "深夜钢琴", "停水二十四小时", "新搬来的", "业主大会", "猫丢了", "年夜饭", "漏水事件", "电梯修好了"}}}},
	{title: "风味地图", original: "Flavor Atlas", year: 2023, rating: 8.7, genres: []string{"纪录", "美食"}, scene: "rings", hue: 30, sample: "1080:45:st", thumbs: true, status: "Continuing", days: 13,
		plot: "每一集从一种味道出发，走到它来的地方。",
		seasons: []showSeason{
			{number: 1, episodes: []string{"一碗面的距离", "盐", "清晨的市场", "火候", "山里的宴席"}},
			{number: 2, episodes: []string{"海的味道", "发酵", "路边摊", "冬天的锅", "回家吃饭"}},
		}},
	{title: "纸箱宇宙", original: "Cardboard Cosmos", year: 2020, genres: []string{"动画", "家庭"}, sample: "720:24:st", status: "Ended", days: 16,
		plot:    "两个孩子用搬家剩下的纸箱造了一艘飞船。",
		seasons: []showSeason{{number: 1, episodes: []string{"起飞", "月亮背面", "纸箱漏了", "回家"}}}},
	{title: "海岸线刑侦组", original: "Coastline Unit", year: 2022, rating: 8.0, genres: []string{"犯罪", "悬疑"}, scene: "sea", hue: 212, sample: "1080:45:51", thumbs: true, status: "Ended", days: 22, studio: "栖云影业",
		plot: "一支只有五个人的沿海刑侦小组，管着三百公里的海岸线。",
		cast: []showRole{{"祁朗", "组长"}, {"骆一苇", "法医"}, {"岑牧", "老刑警"}, {"阮星回", "新人"}},
		seasons: []showSeason{
			{number: 1, poster: true, episodes: []string{"无名船", "退潮之后", "第三个证人", "灯塔下", "走私线", "沉默的码头", "旧案", "暗流", "最后的口供", "涨潮"}},
			{number: 2, episodes: []string{"新来的", "失踪的集装箱", "盐场", "夜钓", "两份口供", "渔火", "冷库", "缆绳", "风暴预警", "收网"}},
		}},
	{title: "夜行书店", original: "The Night Bookshop", year: 2021, rating: 7.6, genres: []string{"奇幻", "爱情"}, scene: "bokeh", hue: 300, sample: "1080:45:st", thumbs: true, status: "Ended", days: 50,
		plot:    "一家只在午夜开门的书店，每位客人只能借走一本书的结局。",
		cast:    []showRole{{"苏既白", "店主"}, {"温以宁", "常客"}},
		seasons: []showSeason{{number: 1, episodes: []string{"第一位客人", "借走的结局", "没有封面的书", "雨夜", "读者来信", "打烊"}}}},
}

type showVideo struct {
	path   string // 相对分类根目录；一级文件夹名就是筛选标签
	sample string
	scene  string // 留空表示不放缩略图
	hue    float64
}

var showVideos = []showVideo{
	{"现场/屋顶音乐会 完整版", "1080:71:51", "beams", 300},
	{"现场/弦乐四重奏 排练实录", "1080:38:st", "beams", 30},
	{"现场/午夜爵士即兴", "1080:27:st", "bokeh", 20},
	{"旅行/环湖骑行 第三天", "1080:14:st", "fields", 0},
	{"旅行/清晨的鱼市", "1080:9:st", "sea", 20},
	{"旅行/雪线徒步", "1080:27:st", "snow", 0},
	{"旅行/小城夜市", "720:4:st", "bokeh", 60},
	{"手作/木勺制作全过程", "1080:38:st", "forest", 250},
	{"手作/给旧相机换蒙皮", "1080:14:st", "rings", 200},
	{"手作/手冲咖啡三种冲法", "1080:9:st", "rings", 20},
	{"延时/云海日出", "2160:4:st", "ridges", 20},
	{"延时/城市天际线二十四小时", "2160:4:st", "city", 0},
	{"延时/星轨", "2160hdr:4:st", "aurora", 60},
	{"家庭聚会 2024", "1080:27:st", "", 0},
	{"新设备开箱", "1080:9:st", "", 0},
	{"云端直播回放", "https://example.invalid/showcase/replay.m3u8", "", 0},
}
